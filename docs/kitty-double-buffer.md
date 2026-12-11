# Kitty double buffering: what exists and what doors still need

The goal: a door paints its interface into an off-screen raster. Only the
pixels that changed are sent to the terminal, nothing blanks between screens,
and art the terminal already holds is never uploaded twice.

## What bbs-common already provides

| Need | Where | Notes |
| --- | --- | --- |
| Back buffer, front-buffer copy, diff | `kitty.Frame` | Keeps the last presented raster. `Present` compares cell strips with `bytes.Equal` and sends nothing, a patch, or a replacement. With `FrameCapabilities.Edit` set, it edits the image in place (`a=f`), so nothing flickers. |
| Changed-rectangle hints | `Frame.Present(…, damage, …)` | `nil` compares the whole raster. A list compares only those regions, and an empty list sends nothing. |
| Dirty-rectangle list on a screen object | `kitty.Damage` (new) | `Mark` while painting, `Take` into `Present`. It deduplicates contained rectangles and caps the list at 32, then merges into the bounding box. |
| Record of what the terminal holds | `kitty.Bank` | Content-addressed (`ContentID`), so the same art is uploaded once per session. `Ensure`, `Place`, `Remove` and LRU limits apply. |
| Knowing when the terminal lost images | `kitty.DropWatch` | Scans outgoing bytes for clears, resets and alternate-screen switches. On a hit, call `Bank.Lost()`, and `Ensure` uploads again. |

The fast compare costs about 77 µs for an unchanged 1280 × 768 frame
(`BenchmarkFrameDiffUnchanged`, M-series laptop). The same frame costs about
1 µs when `Damage` narrows it to one 64 × 64 sprite
(`BenchmarkFrameDiffSpriteWithDamage`). A full compare is cheap enough to be
the default. Damage is the fast path for animation.

## What was missing (and where it is fixed)

1. **No session-level record.** Each door screen created its own images with
   random IDs and freed them on exit, so the next screen uploaded the same art
   again. This is fixed in doorgames-common: `door.Session` now owns one `Bank`,
   and the session's output is watched by a `DropWatch`.
2. **Every screen switches to the alternate screen.** `screen.runOnDisplay`
   sent `?1049h` on entry and `?1049l` on exit. Kitty and Ghostty drop images
   on that switch, and the terminal shows the primary screen between screens.
   That is the blanking. doorgames-common adds a held display: the session
   stays on the alternate screen across screens, and each screen clears with
   cursor home and erase instead of switching buffers.
3. **No damage list on canvases.** `screen.KittyCanvas` now carries a `Damage`
   that callers mark, and it invalidates its frame when the session's bank
   reports a drop.

## How a door uses it

```go
bank := sess.KittyBank()       // shared for the whole session
id, _ := bank.Ensure(art, send) // uploads once, later screens reuse it
release := screen.Hold(sess)    // stay on the alternate screen
defer release()
canvas.Mark(sprite.Bounds())    // optional: say what changed
canvas.Present()                // diff + minimal transmit
```
