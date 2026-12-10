"""Kitty headless backend. Run with kitty +runpy using kitty_tests."""
import json
import re
import resource
import sys
import time

from kitty_tests.base import BaseTest, parse_bytes


def main(cols, rows, cw, ch):
    screen = BaseTest().create_screen(cols, rows, cell_width=cw, cell_height=ch)
    graphics = screen.grman
    active = set()
    while header := sys.stdin.buffer.readline():
        count, dump = map(int, header.split())
        wire = sys.stdin.buffer.read(count)
        if len(wire) != count:
            raise EOFError("truncated terminal input")
        screen.callbacks.clear()
        start = time.perf_counter()
        parse_bytes(screen, wire)
        placements = graphics.update_layers(0, -1, 1, 2 / cols, 2 / rows, cols, rows, cw, ch)
        elapsed = (time.perf_counter() - start) * 1000

        for control in re.findall(rb"\x1b_G([^;\x1b]+)", wire):
            fields = dict(field.split(b"=", 1) for field in control.split(b",") if b"=" in field)
            if fields.get(b"a") == b"T":
                active.add(int(fields[b"i"]))
            elif fields.get(b"a") == b"d" and fields.get(b"d") == b"I":
                active.discard(int(fields[b"i"]))
        images = {
            image["internal_id"]: image
            for image_id in active
            if (image := graphics.image_for_client_id(image_id)) is not None
        }
        layers, pixels = [], []
        for placement in placements:
            image = images[placement["image_id"]]
            frame = image["current_frame_index"]
            data = image["extra_frames"][frame - 1]["data"] if frame else image["data"]
            width, height = image["width"], image["height"]
            mode = "RGBA" if len(data) == width * height * 4 else "RGB"
            src = placement["src_rect"]
            sx, ex = (round(src[key] * width) for key in ("left", "right"))
            sy, ey = (round(src[key] * height) for key in ("top", "bottom"))
            dst = placement["dest_rect"]
            x, right = (round((dst[key] + 1) * cols * cw / 2) for key in ("left", "right"))
            y, bottom = (round((1 - dst[key]) * rows * ch / 2) for key in ("top", "bottom"))
            layers.append([image["client_id"], width, height, mode, x, y, right - x, bottom - y,
                           sx, sy, ex - sx, ey - sy, placement["z_index"], len(data) if dump else 0])
            if dump:
                pixels.append(data)
        usage = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss
        result = {"ms": elapsed, "rss": usage if sys.platform == "darwin" else usage * 1024,
                  "stored": graphics.disk_cache.total_size, "reply_hex": screen.callbacks.wtcbuf.hex(),
                  "layers": layers}
        sys.stdout.buffer.write((json.dumps(result) + "\n").encode())
        for data in pixels:
            sys.stdout.buffer.write(data)
        sys.stdout.buffer.flush()
