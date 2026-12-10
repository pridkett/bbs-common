#!/usr/bin/env python3
"""Compare opaque Kitty updates using a single fixed, scaled canvas."""
import argparse
import base64
from dataclasses import dataclass
from io import BytesIO
import json
from pathlib import Path
import random
import re
import shlex
import statistics
import subprocess
import time

from PIL import Image, ImageChops, ImageDraw


GRID = (172, 52)
CELL = (15, 30)
DEVICE = (GRID[0] * CELL[0], GRID[1] * CELL[1])
SIZE = (1440, 870)
STEPS = 16
BASE_ID = 100
ESC = b"\x1b"
ST = ESC + b"\\"
ERRORS = re.compile(rb";E[A-Z]+:[^\x1b]*")
MODES = ("full", "separate", "rect", "copy")


def apc(control, payload=b""):
    header = ESC + b"_G"
    control = control.encode("ascii")
    if not payload:
        return header + control + ST
    encoded = base64.b64encode(payload)
    chunks = [encoded[i:i + 4096] for i in range(0, len(encoded), 4096)]
    return b"".join(
        header + (control + b"," if i == 0 else b"") +
        (b"m=1;" if i + 1 < len(chunks) else b"m=0;") + chunk + ST
        for i, chunk in enumerate(chunks)
    )


def png(image):
    out = BytesIO()
    image.save(out, "PNG", compress_level=1)
    return out.getvalue()


def place(image, image_id, cells=(0, 0, *GRID), z=10):
    x, y, right, bottom = cells
    cursor = f"\x1b[{y + 1};{x + 1}H".encode("ascii")
    return cursor + apc(f"a=T,i={image_id},p=1,f=100,C=1,c={right - x},r={bottom - y},z={z}", png(image))


def delete(image_id):
    return apc(f"a=d,d=I,i={image_id}")


def write_rect(image, box, frame=None):
    x, y, right, bottom = box
    target = f"r={frame}" if frame is not None else "c=1"
    return apc(f"a=f,i={BASE_ID},{target},X=1,x={x},y={y},s={right-x},v={bottom-y},f=100",
               png(image.crop(box)))


def copy_rect(src, dst, source, destination):
    x, y, right, bottom = source
    dx, dy = destination
    return apc(f"a=c,i={BASE_ID},r={src},c={dst},C=1,X={x},Y={y},x={dx},y={dy},w={right-x},h={bottom-y}")


def show(frame):
    return apc(f"a=a,i={BASE_ID},s=1,c={frame}")


def cell_box(cells):
    x, y, right, bottom = cells
    return x * SIZE[0] // GRID[0], y * SIZE[1] // GRID[1], right * SIZE[0] // GRID[0], bottom * SIZE[1] // GRID[1]


def base_menu(path):
    if path:
        with Image.open(path) as source:
            return source.convert("RGB").resize(SIZE, Image.Resampling.LANCZOS)
    backdrop = Image.new("RGB", SIZE, (28, 20, 17))
    draw = ImageDraw.Draw(backdrop)
    rng = random.Random(441)
    for x in range(SIZE[0]):
        tone = rng.randrange(28)
        draw.line((x, 0, x, 270), fill=(120 + tone, 59 + tone, 31 + tone))
    for row in range(5):
        for col in range(2):
            x, y = 30 + col * 700, 391 + row * 75
            draw.rectangle((x, y, x + 676, y + 64), fill=(57, 38, 26), outline=(170, 107, 58))
            draw.text((x + 27, y + 23), f"Menu option {row * 2 + col + 1}", fill=(255, 225, 185))
    return backdrop


@dataclass
class Sample:
    image: Image.Image
    dirty: tuple
    upload: tuple | None = None


def scenes(menu_path):
    menu = base_menu(menu_path)
    menu_cells = (5, 22, 43, 25)
    bounds = cell_box(menu_cells)
    menu_frames = []
    for step in range(STEPS + 1):
        frame = menu.copy()
        x = bounds[0] + 20 + step * 12
        mark = (x, bounds[1] + 13, x + 23, bounds[1] + 15)
        if step:
            frame.paste((255, 222, 154), mark)
        menu_frames.append((frame, mark))
    samples = [Sample(menu_frames[0][0], menu_frames[0][1])]
    for before, after in zip(menu_frames, menu_frames[1:]):
        mark, new = before[1], after[1]
        samples.append(Sample(after[0], (mark[0], new[1], new[2], new[3]), new))

    scroll = 37
    width, height = SIZE
    world = Image.new("RGB", (width + STEPS * scroll, height))
    draw = ImageDraw.Draw(world)
    rng = random.Random(191)
    terrain = ((42, 71, 42), (80, 111, 57), (145, 122, 67), (47, 78, 119), (111, 91, 60))
    for y in range(0, height, 17):
        for x in range(0, world.width, 17):
            color = rng.choice(terrain)
            draw.rectangle((x, y, x + 16, y + 16), fill=color, outline=tuple(c - 11 for c in color))
            draw.line((x + 2, y + 11, x + 11, y + 4), fill=tuple(c + 10 for c in color))
    map_samples = [
        Sample(world.crop((i * scroll, 0, width + i * scroll, height)), (0, 0, width, height),
               (width - scroll, 0, width, height))
        for i in range(STEPS + 1)
    ]
    return {"menu": (samples, [menu_cells]), "map": (map_samples, [
        (0, 0, GRID[0] // 2, GRID[1] // 2), (GRID[0] // 2, 0, GRID[0], GRID[1] // 2),
        (0, GRID[1] // 2, GRID[0] // 2, GRID[1]), (GRID[0] // 2, GRID[1] // 2, *GRID),
    ])}


class Backend:
    def __init__(self, cmd):
        self.process = subprocess.Popen([*cmd, *map(str, (*GRID, *CELL))],
                                        stdin=subprocess.PIPE, stdout=subprocess.PIPE)

    def send(self, wire, dump=True):
        p = self.process
        p.stdin.write(f"{len(wire)} {int(dump)}\n".encode() + wire)
        p.stdin.flush()
        header = p.stdout.readline()
        if not header:
            raise RuntimeError(f"terminal backend stopped ({p.poll()})")
        result = json.loads(header)
        result["reply"] = bytes.fromhex(result.pop("reply_hex"))
        result["images"] = []
        for layer in result["layers"]:
            _, w, h, color, *_, n = layer
            if n:
                data = p.stdout.read(n)
                result["images"].append(Image.frombytes(color, (w, h), data))
        return result

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.process.stdin.close()
        self.process.stdout.close()
        code = self.process.wait()
        if code:
            raise RuntimeError(f"terminal backend exited with {code}")


def render(snapshot):
    canvas = Image.new("RGB", DEVICE)
    for layer, source in sorted(zip(snapshot["layers"], snapshot["images"]), key=lambda t: t[0][-2]):
        _, _, _, _, x, y, dw, dh, sx, sy, sw, sh, *_ = layer
        tile = source.crop((sx, sy, sx + sw, sy + sh))
        canvas.paste(tile.convert("RGB").resize((dw, dh), Image.Resampling.BILINEAR), (x, y))
    return canvas


def reference(snapshot, expected):
    layer = snapshot["layers"][0]
    _, _, _, _, x, y, dw, dh, sx, sy, sw, sh, *_ = layer
    canvas = Image.new("RGB", DEVICE)
    canvas.paste(expected.crop((sx, sy, sx + sw, sy + sh)).resize((dw, dh), Image.Resampling.BILINEAR), (x, y))
    return canvas


def unchanged_pixels(difference):
    r, g, b = difference.split()
    return ImageChops.lighter(ImageChops.lighter(r, g), b).histogram()[0]


def probe_pixel(snapshot):
    if len(snapshot["images"]) == 1:
        return snapshot["images"][0].convert("RGBA").getpixel((2, 3))
    return None


def probe(cmd):
    black = Image.new("RGB", SIZE)
    bright = black.copy()
    bright.paste((255, 120, 40), (2, 3, 10, 6))
    root = place(black, BASE_ID)
    edit = write_rect(bright, (2, 3, 10, 6))
    with Backend(cmd) as terminal:
        advertised = terminal.send(b"".join(
            apc(f"a=q,i={i},e={action},{keys}") for i, (action, keys) in
            enumerate((("f", "r=1,X=1"), ("a", "c=2"), ("c", "C=1")), 1)
        ), dump=False)["reply"].decode("ascii", "replace")
        base = terminal.send(root)
        if not base["images"]:
            raise RuntimeError(f"terminal did not display the baseline image: {base['reply']!r}")
        start_layout = [row[:-1] for row in base["layers"]]
        staged = terminal.send(edit)
        inactive_isolated = probe_pixel(staged) == (0, 0, 0, 255)
        selected = terminal.send(show(2))
        rect = (inactive_isolated and not ERRORS.search(staged["reply"] + selected["reply"]) and
                [row[:-1] for row in selected["layers"]] == start_layout and
                probe_pixel(selected) == (255, 120, 40, 255))
        fill = terminal.send(copy_rect(1, 2, (2, 3, 10, 6), (2, 3)))
        copy = (rect and not ERRORS.search(fill["reply"]) and
                probe_pixel(fill) == (0, 0, 0, 255))
        root_edit = terminal.send(show(1) + write_rect(bright, (2, 3, 10, 6), 1))
        supports_root_edit = (not ERRORS.search(root_edit["reply"]) and
                              probe_pixel(root_edit) == (255, 120, 40, 255))
        # Exercise transparency overwrite separately from opaque changes.
        clear = Image.new("RGBA", SIZE, (0, 0, 0, 0))
        overwrite = terminal.send(show(2) + write_rect(bright, (2, 3, 3, 4), 2) +
                                  write_rect(clear, (2, 3, 3, 4), 2))
        supports_overwrite = (rect and not ERRORS.search(overwrite["reply"]) and
                              probe_pixel(overwrite) == (0, 0, 0, 0))
    return {"rect": rect, "copy": copy, "root_edit": supports_root_edit,
            "transparent_overwrite": supports_overwrite, "feature_replies": advertised,
            "edit_reply": staged["reply"].decode("ascii", "replace"),
            "copy_reply": fill["reply"].decode("ascii", "replace")}


def benchmark(cmd, scene, mode, samples, assigned_cells, capability):
    used = "full" if (mode == "rect" and not capability["rect"] or
                      mode == "copy" and not capability["copy"]) else mode
    encoded_times, terminal_times, wire_sizes = [], [], []
    largest_diff = 0
    with Backend(cmd) as terminal:
        base = place(samples[0].image, BASE_ID)
        initial = terminal.send(base)
        if len(initial["layers"]) != 1:
            raise RuntimeError("expected a single initial placement")
        baseline_layout = initial["layers"][0][:-1]
        if used in ("rect", "copy"):
            # Allocate two slots once. Each subsequent edit targets an existing frame.
            first = samples[0].image
            terminal.send(write_rect(first, (0, 0, 1, 1)) * 2, dump=False)
        for step, sample in enumerate(samples[1:], 1):
            target = 2 + step % 2
            start = time.perf_counter()
            if used == "full":
                wire = place(sample.image, BASE_ID + step) + delete(BASE_ID + step - 1)
            elif used == "separate":
                wire = b""
                for i, cells in enumerate(assigned_cells):
                    patch = BASE_ID + 1 + step * len(assigned_cells) + i
                    wire += place(sample.image.crop(cell_box(cells)), patch, cells, 11)
                    if step > 1:
                        wire += delete(patch - len(assigned_cells))
            elif used == "copy" and scene == "map":
                previous = 5 - target if step > 1 else 1
                exposed = sample.upload
                dx = SIZE[0] - exposed[0]
                wire = copy_rect(previous, target, (dx, 0, *SIZE), (0, 0))
                wire += write_rect(sample.image, exposed, target) + show(target)
            else:
                # This slot may still contain the glint from two steps ago.
                old = samples[max(0, step - 2)].dirty
                if used == "copy":
                    x, y, _, _ = old
                    wire = copy_rect(1, target, old, (x, y))
                    wire += write_rect(sample.image, sample.upload, target) + show(target)
                else:
                    dirty = (min(old[0], sample.dirty[0]), min(old[1], sample.dirty[1]),
                             max(old[2], sample.dirty[2]), max(old[3], sample.dirty[3]))
                    wire = write_rect(sample.image, dirty, target) + show(target)
            encoded_times.append((time.perf_counter() - start) * 1000)
            result = terminal.send(wire)
            if error := ERRORS.search(result["reply"]):
                raise RuntimeError(f"{scene} {used} frame {step}: {error.group()!r}")
            terminal_times.append(result["ms"])
            wire_sizes.append(len(wire))
            if used in ("rect", "copy"):
                if len(result["layers"]) != 1 or result["layers"][0][:-1] != baseline_layout:
                    raise RuntimeError("image-local update moved or resized the base placement")
                if ImageChops.difference(result["images"][0].convert("RGB"), sample.image).getbbox():
                    raise RuntimeError(f"{scene} {used}: source pixels differ at frame {step}")
            diff = ImageChops.difference(render(result), reference(initial, sample.image))
            pixel_diff = DEVICE[0] * DEVICE[1] - unchanged_pixels(diff)
            if used != "separate" and pixel_diff:
                raise RuntimeError(f"{scene} {used} frame {step}: {pixel_diff} differing device pixels")
            largest_diff = max(largest_diff, pixel_diff)
        last = terminal.send(b"", dump=False)
    return {"scene": scene, "requested": mode, "used": used,
            "bytes": round(statistics.mean(wire_sizes)), "max_bytes": max(wire_sizes),
            "encode_ms": round(statistics.median(encoded_times), 3),
            "process_ms": round(statistics.median(terminal_times), 3),
            "peak_rss_mib": round(last["rss"] / 2**20, 2),
            "stored_mib": round(last["stored"] / 2**20, 2) if "stored" in last else None,
            "max_differing_device_pixels": largest_diff}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--backend", required=True, help="backend command before geometry arguments")
    parser.add_argument("--menu-png", type=Path, help="optional screenshot for the menu workload")
    parser.add_argument("--scene", choices=("menu", "map"), action="append")
    parser.add_argument("--mode", choices=MODES, action="append")
    args = parser.parse_args()
    cmd = shlex.split(args.backend)
    capability = probe(cmd)
    print(json.dumps({"capability": capability}), flush=True)
    fixtures = scenes(args.menu_png)
    for scene in args.scene or fixtures:
        samples, patches = fixtures[scene]
        for mode in args.mode or MODES:
            print(json.dumps(benchmark(cmd, scene, mode, samples, patches, capability)), flush=True)


if __name__ == "__main__":
    main()
