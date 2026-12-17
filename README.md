# bbs-common

Go building blocks for bulletin board systems and door games that run on
modern terminals: the plumbing that a BBS and the games it launches both
need, so they agree on how a caller's line behaves.

| Package | What it does |
| --- | --- |
| [`pacer`](pacer) | Simulates a modem line. Wraps a writer and delivers output at a chosen baud rate (300 to 115200 bps, 10 bits per character), counting UTF-8 sequences or CP437 bytes. Sound cues pass at full speed. |
| [`ansi`](ansi) | DOS color attributes as SGR sequences, and stripping colors or all control sequences for callers without ANSI. |
| [`cp437`](cp437) | Decodes legacy code page 437 bytes (original art, help files, old saves and DOS doors) to UTF-8, keeping ANSI sequences intact. Text is UTF-8 everywhere else. |
| [`cells`](cells) | Display width for UTF-8 text: `Width`, `Truncate`, `PadLeft`, `PadRight`, `Center`, `Fit`. Box drawing is one cell, wide characters two, escape sequences none. Use it instead of `len` for columns. |
| [`wrap`](wrap) | Word wrapping of UTF-8 text by display width. Escape sequences take no room, long words split only when they must, and colors carry over to the next line. |
| [`input`](input) | Decodes keys from escape sequences and SGR mouse reports (press, wheel, hover, drag, release) into one comparable `Key`; a typed character is its Unicode code point. |
| [`lightbar`](lightbar) | The navigation model behind lightbar menus: arrows, Tab, Home/End, paging, multiple columns, headings and disabled rows the bar skips, mouse hit-testing, multi-character shortcuts and the `[K]` hotkey marker. It draws nothing, so each program keeps its own look. |
| [`terminal`](terminal) | A full-screen toolkit on one caller's connection: `Console` with line and hotkey input, lightbar menus over ANSI artwork with mouse hotspots, modal forms (text, secret and choice fields with validation), boxed dialogs (`Dialog`, `Confirm`, `Alert`), a cell `Canvas` with panels and themes, a message editor and MCI/pipe-code rendering. Every widget falls back to plain lines for callers without ANSI. |
| [`kitty`](kitty) | Probes a caller's terminal without losing keystrokes and provides [viewport geometry, image placement, and incremental frame updates](#kitty-graphics). |
| [`theme`](theme) | JSON layouts for Kitty menus and pages, shared backdrops, live text, hotspots and lightbars. |
| [`tap`](tap) | The complete-clip profile of the terminal audio protocol: capabilities, clip limits (music up to three minutes and 1 MiB) and the upload, play and delete sequences. `tap.Bank` uploads each sound once and keeps what the terminal holds within a `Budget` (64 clips, 24 MiB of decoded effects and 144 MiB of music by default, two three-minute stereo tracks), deleting the least recently played sounds first, so a sound pack may hold up to 96 sounds. |
| [`doorctx`](doorctx) | The launch context a BBS hands a door game: caller, time left, terminal size, Kitty, audio and simulated baud rate. |
| [`doorlog`](doorlog) | How a door sends its logs to the BBS: one JSON line per record (the shape `slog.NewJSONHandler` writes) on the descriptor named by `AFTERBAUD_LOG_FD`. `Open` gives a door a non-blocking `*slog.Logger` for it, falling back to a file when run from a shell, and `OpenWriter` also returns the `Writer` so the door can `Flush` at hang-up; `ParseLine` is the host's side, reading JSON, slog text or plain lines into clean records. |

```go
line := pacer.New(ctx, conn, pacer.UTF8)
line.SetBaudRate(2400)
fmt.Fprint(line, ansi.Attribute(0x1e)+"Welcome to the board!"+ansi.Reset)
```

A door game reads its launch context and paces its own output:

```go
c, err := doorctx.Load()
if err != nil {
	log.Fatal(err)
}
out := pacer.New(context.Background(), os.Stdout, pacer.Bytes)
out.SetBaudRate(c.BaudRate)
```

## Kitty graphics

### Choose the drawing geometry

Create a `kitty.Viewport` with `NewViewport` from the drawable grid's cell count
and reported total pixel size. Pass `image.Point{}` if the pixel size is unknown.
The viewport then supplies a logical 8×16 raster per cell and marks it as estimated.
Use `terminal.Profile.KittyViewport()` when the profile supplies the cell and pixel
dimensions. If the session reports the total pixel size directly, pass that to
`NewViewport` to preserve any remainder from division by the cell count.

For a responsive screen, lay out and draw against `viewport.Pixels` or use
`CellBox` for the device pixel rectangle of a particular cell region. For fixed
art or a game with a virtual resolution, `Fit` centers the source raster in the
cell region and preserves its aspect ratio subject to whole-pixel rounding.
Paint `Mapping.Destination` and use the same `Mapping` for pointer input. A game
can handle camera movement in its own source coordinates.

Viewport cell rectangles are one-based with exclusive maximum edges. For a
zero-based `terminal.Rect`, add one to both corners when converting it to a viewport
rectangle. Pixel rectangles are zero-based in the terminal. For a frame starting
away from the terminal origin, subtract the minimum corner returned by `CellBox`
from the fitted destination before drawing. Paint any margins into the raster as well.

```go
viewport := kitty.NewViewport(image.Pt(80, 25), image.Pt(800, 400))
screen := image.Rect(1, 1, 81, 26)
source := image.Rect(0, 0, 640, 350)
mapping, fits := viewport.Fit(source, screen)
if fits {
    // Draw source into mapping.Destination.
    pixel, onScreen := viewport.CellCenter(40, 13) // e.g. an SGR mouse report
    if onScreen {
        point, onImage := mapping.SourceAt(pixel)
        if onImage {
            fmt.Println(point) // (316,175)
        }
    }
}
```

`SourceAt` rejects clicks in the margins. Build a new viewport and mapping after a
resize so drawing and hit testing use the same geometry.

### Keep images in a bank

Use a `kitty.Bank` per connection for immutable assets such as theme backdrops,
door art, and sprite sheets. Uploaded image data and visible placements have
separate lifetimes:

- **Image data** is uploaded once by `bank.Ensure(png)` or `bank.Show(png, placement)`,
  under an ID derived from its bytes. It stays in the terminal until the bank needs
  room, the caller releases it, or the terminal drops it.
- **A placement** shows an uploaded image in a cell rectangle. `Show` or `Place` with
  the same `PlacementID` moves it without uploading again. `bank.Remove(placement)`
  hides it while keeping the data for the next screen.

`Bank.Limit` caps the decoded size (width × height × 4) of the stored images; the
zero value uses `DefaultBankLimit`, 64 MiB. Before an upload would exceed the cap,
the bank frees the least recently used assets that have no placement. It never frees
an asset that is on screen, so a screen larger than the cap still gets every image.

| Event | Call | Effect |
| --- | --- | --- |
| Leave a full-screen view that may be entered again | `bank.ClearPlacements()` | Hides everything and keeps the data |
| Graphics turned off during a call | `bank.Reset()` | Frees every uploaded image |
| The terminal cleared or reset, so its images may be gone | `bank.Lost()` | Sends nothing; the next use uploads again |
| One image known to be gone | `bank.Missing(id)` | That image is uploaded again on next use |
| Put the image layer back after `Lost` or `Missing` | `bank.Restore()` | Uploads what is missing and resends every recorded placement |

Bank commands are quiet (`q=2`), so a terminal does not report a missing image.
Detect drops by watching your own output. Pass every write, including relayed door
output, to a `kitty.DropWatch`. When `Scan` reports ED 2, ED 3, RIS, or an alternate
screen switch, call `bank.Lost()` and `frame.Invalidate()`. Set
`PlacementClearFreesData` for clients, such as the xterm.js image addon, that free
image data when every placement is deleted.

An already encoded PNG can be reused for as long as its bytes do not change. The
bank keeps a reference to them for `Restore`, so do not modify the slice after
passing it. Rasters that change from frame to frame belong to a `Frame`, not a bank.

### Present a frame

For an opaque, zero-origin `image.NRGBA` covering a rectangle of cells, obtain a
placement with `viewport.FramePlacement(cells, z)`. Keep one `kitty.Frame` per
presented surface on the session's output goroutine. Call
`frame.Present(next, placement, damage, send)` with `damage == nil` to compare
against the previous submitted raster. To supply damage yourself, use frame-local
pixel rectangles covering every changed pixel. When a focus marker moves, include
both the area it left and the area it entered.

`Frame` selects between several patches, one bounding patch, and a full replacement
using estimated cost. Patches require measured, uniform cell dimensions and a
raster that maps to those cells 1:1. First presentations and changes in geometry
send a full frame. Estimated geometry and fractional cell dimensions also use full
replacements when pixels change. `FrameUpdate.Bytes` counts the Kitty command
bytes submitted before transport compression. Measure client-visible latency
separately.

For optional animation, supply the previous and next dirty rectangles to
`frame.PresentPatches(next, placement, damage, maxBytes, send)`. Its byte limit
includes uploads, cursor moves, and deletes. `UpdateSkipped` means the terminal
and the presenter's saved pixels are untouched. Discard the tentative raster
changes or restore them from your last displayed frame. A regular `Present`
still handles input-driven or full-frame updates.

#### Ownership and serialized output

A `Frame` belongs to one surface on one connection and is not safe for concurrent
use. Call it from the goroutine that owns the connection's output, and let `send`
write each update in one piece before any other output, so text never lands inside
an image command. When an update succeeds, the frame records the submitted raster,
placement, and image IDs. It assumes the terminal retains those images until an
invalidating event occurs. Call `frame.Close(send)` before leaving the Kitty screen
to release its images.

#### What invalidates the previous frame

| Event | Who notices | Next presentation |
| --- | --- | --- |
| New placement or raster size, such as after a resize | `Present` | Full image; the old one is deleted |
| `send` returns an error | `Present` | Ends any cut-off command, frees the IDs it may have created, sends a full image |
| ED 2, ED 3, RIS or alternate-screen switch written outside the frame | Caller: `frame.Invalidate()` | Full image even if no pixel changed |
| Text written into cells under the frame | Caller: `frame.Refresh(regions...)` | Resends those cells, or the full image for scaled frames |

Use `Invalidate` when you cannot tell what the terminal still shows. It is how a
caller forces a refresh. `Refresh` is cheaper when you know which cells were
disturbed. Some clients keep one image per cell, so text removes the image in
those cells, and `Refresh` resends them even if their pixels did not change.

#### Damage

With `damage == nil`, `Present` compares the whole raster with the last submitted one.
Caller-supplied damage only narrows that comparison. Rectangles whose pixels did not
change send nothing. Anything outside the damage is assumed to be unchanged. When an
object moves, the damage must include both the rectangle it left and the rectangle
it entered. Otherwise the vacated pixels keep their old picture.

Each update uses at most 16 live patch images. Beyond that, `Present` merges them
into a bounding patch or sends a full image.

#### Measure bytes, encoding, and latency separately

`FrameUpdate.Bytes` is the size of the Kitty commands submitted, before transport
compression. `FrameUpdate.Encode` is the time spent encoding PNGs. A nil error from
`send` means only that the bytes left your process. It does not mean the terminal
parsed or showed them. To measure input-to-visible latency, call `probe.Sync(ctx, out)`
after the update. It sends a Device Attributes request and returns when the terminal
answers. Terminals answer in order, so by then the terminal has parsed the frame.
Measure from the input event to the return of `Sync`.

### Cover a frame with a dialog

Keep the exact raster you last presented, including focus and any footer, while
the dialog owns input. Build `kitty.Layer` values with frame-local pixel bounds
and a source image. Layers are drawn back to front. `Opacity` ranges from 0 to
255 and multiplies the image's own alpha. Use `kitty.Compose` to flatten layers
into a raster when you need the composite in memory.

```go
layers := []kitty.Layer{
    {Bounds: base.Bounds(), Image: image.NewUniform(color.NRGBA{A: 128}), Opacity: 255},
    {Bounds: panelBounds, Image: dialogArt, Opacity: 255},
}
caps := kitty.LayerCapabilities{}
if err := frame.PresentLayers(base, placement, layers, caps, send); err != nil {
    return err
}
// Route input to the dialog until dismissal.
return frame.PresentLayers(base, placement, nil, caps, send)
```

The zero capability value software-composites the dialog and submits it with
the base's original placement. If a host has verified that a client blends
overlapping Kitty placements and reveals the underlying images after deletion,
it may set `StackedAlpha`. For a 1:1 frame this uploads an overlay above the base
and any patches. Dismissal only deletes the overlay. Estimates, scaling, and
fractional cell dimensions use the software path. Rebuild the base and dialog
together on resize. `Present` and `Close` also release a live overlay.

`SynchronizedOutput` independently brackets each write with DEC private mode
2026. Enable it only when the host knows the terminal supports it. The baseline
Kitty probe establishes neither capability. BRE exercises both paths with
AgentTerm and uses software composition on connections without verified stacking.
See the [shared Kitty graphics roadmap](https://github.com/pridkett/bbs-common/issues/7)
for further work.

The [scaled-image update study](tools/kitty-frame-study/README.md) compares
image-local edits, rectangle copies, separate placements, and full uploads.

## License

MIT. See [LICENSE](LICENSE).
