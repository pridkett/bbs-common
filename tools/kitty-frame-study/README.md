# Kitty updates on a scaled canvas

This experiment feeds the same Kitty commands to real terminal cores and
compares their visible image data with a full-image reference. It covers
[bbs-common #13](https://github.com/pridkett/bbs-common/issues/13). The study
leaves the library API and default presenter intact.

## Results

The test used a 1440×870 source placed over 172×52 cells at 15×30 device pixels
per cell, a 2580×1560 viewport. Each run presented 16 updates after its initial
upload. The menu base came from a BRE main-menu capture. The moving map used
deterministic terrain and scrolled horizontally by 37 source pixels per update.

| Scene and update | Mean bytes on the wire | Largest device-pixel difference |
| --- | ---: | ---: |
| BRE menu, full upload | 583,813 | 0 |
| BRE menu, separate cell-aligned placement | 7,196 | 24,240 |
| BRE menu, image-local rectangle | 372 | 0 |
| BRE menu, copy from base and upload a glint | 238 | 0 |
| Map, full upload | 74,162 | 0 |
| Map, four separate cell-aligned placements | 86,720 | 3,815 |
| Map, image-local rectangle covering the changed view | 74,165 | 0 |
| Map, copy overlap and upload exposed strip | 6,322 | 0 |

Image-local updates kept the original placement, destination rectangle and
source rectangle. Every visible source raster also matched the expected image
exactly on both Kitty and libghostty-vt. Pixel differences above are from
compositing the placements supplied by each terminal core with the same
software resampler used for the reference. The measurements cover placement
geometry and source pixels. They exclude the applications' GPU compositors.

The timings are median milliseconds spent processing each submission in the
terminal core and preparing its placement state. They exclude encoding, SSH,
GPU upload and refresh. Each row also shows peak RSS of the headless helper in
MiB, which includes the runtime and pixel readback. Compare RSS within a
terminal. Kitty's reported image disk-cache usage was 4.78 MiB for full uploads
and 14.34 MiB with a root plus two working frames on both workloads. AgentTerm's
stored pixel data was 4.78 MiB for full uploads.

| Terminal and scene | Full, ms / MiB | Separate, ms / MiB | Image rectangle, ms / MiB | Copy, ms / MiB |
| --- | ---: | ---: | ---: | ---: |
| libghostty-vt 1.0.2, menu | 6.518 / 19.80 | 0.125 / 14.62 | 0.029 / 19.38 | 0.028 / 19.42 |
| libghostty-vt 1.0.2, map | 3.341 / 18.59 | 3.582 / 29.91 | 3.415 / 28.17 | 0.362 / 18.75 |
| Kitty 0.51.1, menu | 32.473 / 63.30 | 0.462 / 56.02 | 0.659 / 80.88 | 1.184 / 79.77 |
| Kitty 0.51.1, map | 20.899 / 61.05 | 21.855 / 66.23 | 20.655 / 79.11 | 2.232 / 74.36 |
| AgentTerm ff61b96, menu | 13.213 / 46.05 | 0.217 / 34.02 | Uses full upload | Uses full upload |
| AgentTerm ff61b96, map | 5.007 / 31.73 | 5.143 / 46.00 | Uses full upload | Uses full upload |

Median PNG encoding time in the libghostty-vt run was 18.55 ms for a full
menu image and 0.108 ms for an image-local rectangle. For the map it was
12.41 ms for a full image and 0.491 ms for the exposed strip. These are local
microbenchmarks on Apple Silicon with PNG compression level 1. The map result
applies to scrolling over reusable pixels. A map that redraws most of its
terrain or overlays has a different cost.

## Capability and integration decisions

- **Kitty 0.51.1** advertised frame edits, frame selection and overwrite copies
  in its feature replies. Its graphics core also performed all three
  operations, including replacing a pixel with transparency.
- **libghostty-vt 1.0.2** rejected the feature-query form with a dimensions
  error. Its graphics core nevertheless performed rectangle edits, selection,
  copies and transparency overwrite. Feature-query failure can miss terminals
  that support the operations themselves.
- **AgentTerm ff61b96** rejected the frame edit and composition actions. The
  study selected full uploads in both cases and reproduced the full-image
  reference. Scaled decorative BRE updates can instead stay static on this
  path, as they currently do.
- For a moving glint, start with bounded PNG rectangle edits on two alternating
  work frames. The combined update stays below 500 bytes in this capture.
  Copying from the clean base saves another 134 bytes per tick and adds a
  command and a detected capability. Kitty's processing result favors the
  rectangle-only variant for this workload.
- For scrolling a map, copy the common region from the currently displayed
  frame into the inactive frame, upload the exposed strip, then select that
  frame. Copying between frames permits overlapping source and destination
  coordinates.
- Verify the exact operations on a private test image before choosing this path.
  Stage all changes in the inactive frame before selecting it. Bound the frame
  IDs and image memory, and invalidate and rebuild after reset, resize or a write
  failure. When a client rejects an operation, use a full replacement or skip an
  optional decoration. The scaled separate-patch experiment shows that cell
  snapping alone cannot guarantee pixel alignment.

[Kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/#animation) ·
[libghostty-vt image API](https://lib.ghostty.org/vt/guide-images.html)

## Reproduce

Run from the bbs-common repository root with Python and Pillow. Pass a local BRE
screenshot with the menu PNG option for representative bandwidth. Omit it for
a generated menu. Use the scene and mode options to run individual cases.

For Ghostty's headless core, use the installed headers and library from the
[libghostty-vt 1.0.2 XCFramework](https://lib.ghostty.org/vt/installing.html)
and libpng.

    SDK=/path/to/ghostty-vt.xcframework/macos-arm64_x86_64
    cc -O2 -I"$SDK/Headers" $(pkg-config --cflags libpng) \
      tools/kitty-frame-study/ghostty.c "$SDK/libghostty-vt.a" \
      $(pkg-config --libs libpng) -o /tmp/ghostty-frame-study
    python3 tools/kitty-frame-study/study.py \
      --backend /tmp/ghostty-frame-study --menu-png /path/to/menu.png

Kitty includes the headless parser and graphics-manager helpers in its binary.
Give the experiment a temporary image cache.

    export KITTY_CACHE_DIRECTORY="$(mktemp -d)"
    python3 tools/kitty-frame-study/study.py --menu-png /path/to/menu.png \
      --backend "/Applications/kitty.app/Contents/MacOS/kitty +runpy 'import runpy,sys; runpy.run_path(\"tools/kitty-frame-study/kitty_backend.py\")[\"main\"](*map(int,sys.argv[1:]))'"

Build the AgentTerm backend from an AgentTerm checkout to use its existing
module requirements. This test helper is outside the bbs-common package build.

    go -C /path/to/agentterm build -o /tmp/agentterm-frame-study \
      "$PWD/tools/kitty-frame-study/agentterm.go"
    python3 tools/kitty-frame-study/study.py \
      --backend /tmp/agentterm-frame-study --menu-png /path/to/menu.png
