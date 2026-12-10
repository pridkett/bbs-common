#include <ghostty/vt.h>
#include <png.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>
#include <time.h>

static void check(GhosttyResult result) {
    if (result != GHOSTTY_SUCCESS) {
        fprintf(stderr, "libghostty-vt error %d\n", result);
        exit(1);
    }
}

static bool decode_png(void *userdata, const GhosttyAllocator *alloc,
                       const uint8_t *data, size_t len, GhosttySysImage *out) {
    png_image png = {.version = PNG_IMAGE_VERSION};
    if (!png_image_begin_read_from_memory(&png, data, len)) return false;
    png.format = PNG_FORMAT_RGBA;
    const size_t size = PNG_IMAGE_SIZE(png);
    uint8_t *pixels = ghostty_alloc(alloc, size);
    if (!pixels || !png_image_finish_read(&png, NULL, pixels, 0, NULL)) {
        if (pixels) ghostty_free(alloc, pixels, size);
        png_image_free(&png);
        return false;
    }
    *out = (GhosttySysImage){.width = png.width, .height = png.height,
                             .data = pixels, .data_len = size};
    png_image_free(&png);
    return true;
}

struct replies {
    uint8_t bytes[4096];
    size_t len;
};

static void reply(GhosttyTerminal term, void *userdata, const uint8_t *data, size_t len) {
    struct replies *r = userdata;
    if (len > sizeof(r->bytes) - r->len) exit(2);
    memcpy(r->bytes + r->len, data, len);
    r->len += len;
}

static double now_ms(void) {
    struct timespec now;
    clock_gettime(CLOCK_MONOTONIC, &now);
    return now.tv_sec * 1000.0 + now.tv_nsec / 1e6;
}

struct layer {
    uint32_t id, width, height, offset_x, offset_y, dw, dh, sx, sy, sw, sh;
    int32_t col, row, z;
    GhosttyKittyImageFormat format;
    GhosttyString pixels;
};

int main(int argc, char **argv) {
    if (argc != 5) return 2;
    const int cols = atoi(argv[1]), rows = atoi(argv[2]);
    const int cw = atoi(argv[3]), ch = atoi(argv[4]);
    GhosttyTerminal term;
    GhosttyRenderState render;
    GhosttyRenderStateImageIterator iter;
    struct replies replies = {0};
    uint64_t limit = 64 * 1024 * 1024;
    check(ghostty_sys_set(GHOSTTY_SYS_OPT_DECODE_PNG, (const void *)decode_png));
    check(ghostty_terminal_new(NULL, &term, cols, rows));
    check(ghostty_terminal_resize(term, cols, rows, cw, ch));
    check(ghostty_terminal_set(term, GHOSTTY_TERMINAL_OPT_USERDATA, &replies));
    check(ghostty_terminal_set(term, GHOSTTY_TERMINAL_OPT_WRITE_PTY, (const void *)reply));
    check(ghostty_terminal_set(term, GHOSTTY_TERMINAL_OPT_KITTY_IMAGE_STORAGE_LIMIT, &limit));
    check(ghostty_render_state_new(NULL, &render));
    check(ghostty_render_state_image_iterator_new(NULL, &iter));

    char line[80];
    while (fgets(line, sizeof(line), stdin)) {
        size_t len;
        int dump;
        if (sscanf(line, "%zu %d", &len, &dump) != 2 || len > 16 * 1024 * 1024) return 2;
        uint8_t *wire = malloc(len ? len : 1);
        if (!wire || fread(wire, 1, len, stdin) != len) return 2;
        replies.len = 0;
        double start = now_ms();
        ghostty_terminal_vt_write(term, wire, len);
        check(ghostty_render_state_update(render, term));
        double elapsed = now_ms() - start;
        free(wire);

        check(ghostty_render_state_get(render, GHOSTTY_RENDER_STATE_DATA_IMAGE_ITERATOR, &iter));
        GhosttyKittyGraphics graphics;
        check(ghostty_terminal_get(term, GHOSTTY_TERMINAL_DATA_KITTY_GRAPHICS, &graphics));
        struct layer layers[32];
        size_t count = 0;
        struct rusage usage;
        getrusage(RUSAGE_SELF, &usage);
#ifdef __APPLE__
        long rss = usage.ru_maxrss;
#else
        long rss = usage.ru_maxrss * 1024;
#endif
        printf("{\"ms\":%.4f,\"rss\":%ld,\"reply_hex\":\"", elapsed, rss);
        for (size_t i = 0; i < replies.len; i++) printf("%02x", replies.bytes[i]);
        printf("\",\"layers\":[");
        while (ghostty_render_state_image_iterator_next(iter)) {
            if (count == sizeof(layers) / sizeof(layers[0])) return 2;
            struct layer *p = &layers[count];
#define GET(field, kind) check(ghostty_render_state_image_get(iter, GHOSTTY_RENDER_STATE_IMAGE_DATA_##kind, &p->field))
            GET(id, IMAGE_ID); GET(col, VIEWPORT_COL); GET(row, VIEWPORT_ROW); GET(z, Z);
            GET(offset_x, CELL_OFFSET_X); GET(offset_y, CELL_OFFSET_Y);
            GET(dw, PIXEL_WIDTH); GET(dh, PIXEL_HEIGHT);
            GET(sx, SOURCE_X); GET(sy, SOURCE_Y); GET(sw, SOURCE_WIDTH); GET(sh, SOURCE_HEIGHT);
#undef GET
            GhosttyKittyGraphicsImage image = ghostty_kitty_graphics_image(graphics, p->id);
#define GET(field, kind) check(ghostty_kitty_graphics_image_get(image, GHOSTTY_KITTY_GRAPHICS_IMAGE_DATA_##kind, &p->field))
            GET(width, WIDTH); GET(height, HEIGHT); GET(format, FORMAT); GET(pixels, PIXELS);
#undef GET
            bool rgba = p->format == GHOSTTY_KITTY_IMAGE_FORMAT_RGBA;
            if (!rgba && p->format != GHOSTTY_KITTY_IMAGE_FORMAT_RGB) return 2;
            printf("%s[%u,%u,%u,\"%s\",%d,%d,%u,%u,%u,%u,%u,%u,%d,%zu]",
                   count ? "," : "", p->id, p->width, p->height, rgba ? "RGBA" : "RGB",
                   p->col * cw + (int)p->offset_x, p->row * ch + (int)p->offset_y,
                   p->dw, p->dh, p->sx, p->sy, p->sw, p->sh, p->z, dump ? p->pixels.len : 0);
            count++;
        }
        puts("]}");
        if (dump) for (size_t i = 0; i < count; i++) {
            fwrite(layers[i].pixels.ptr, 1, layers[i].pixels.len, stdout);
        }
        fflush(stdout);
    }
    ghostty_render_state_image_iterator_free(iter);
    ghostty_render_state_free(render);
    ghostty_terminal_free(term);
    return 0;
}
