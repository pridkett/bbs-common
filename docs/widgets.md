# Pixel widgets for Kitty door screens

Status: plan, written before the code. Package `widget` in bbs-common, with a
host adapter in doorgames-common `screen`.

## Why

Games such as BRE and The Realms hand-roll their graphical screens: each keeps
its own list of rectangles to hit-test, its own focus index, its own glint and
its own repaint rules. `terminal.HotspotMap` covers rectangular cells on static
ANSI screens, `screen.Slider` and `screen.Modal` cover one control each, and
`KittyPanels.ReadPrompt` covers a row of buttons. Nothing offers controls of any
shape, a focus graph across them, toggles, scrolling text, text entry or modal
dialogs over a pixel raster. A game should be able to say "a blood-splotch
button here, an axe there, a scroll of lore below" and get keyboard and mouse
handling, focus art and minimal repaints for free.

## Layers

1. `bbs-common/widget` (pure: no door I/O, no Kitty escape codes). It owns a
   raster, a widget tree, focus, pointer capture and dirty rectangles. Input
   arrives as `input.Key` (keyboard) or `widget.Pointer` (pixels). Output is
   a list of `Action`s and damaged rectangles; `Paint` repaints only those.
2. `doorgames-common/screen.Widgets` (adapter). It maps `door.Key` mouse cells
   to canvas pixels, runs the screen on a `KittyCanvas`, sends damage with
   `PresentPatches` (falling back to `Present`), rebuilds on resize and
   restarts the focused widget's terminal-side animation after each Present,
   because `KittyCanvas.Animate` stops at the next canvas change. For callers
   without Kitty it describes the screen as a `screen.Menu`.

The adapter consumes only the public `Present`/`PresentPatches`/`Animate`
APIs and passes damage rectangles, so it is independent of how
`kitty.Frame` diffs or double-buffers.

## Core model

```go
type Shape interface {
    Bounds() image.Rectangle        // canvas pixels
    Contains(image.Point) bool      // pixel exact
    Mask() *image.Alpha             // coverage over Bounds
}
Rect(r)                             // plain rectangle
MaskShape(img, at, threshold)       // from an image's alpha channel
Polygon(points...)                  // rasterized with x/image/vector
```

Hit tests first reject on `Bounds`, then read one mask byte, so they cost
nothing beyond a loop over widgets in the active layer.

Every widget embeds `widget.Node` (ID, Shape, hotkey, tab order, disabled,
focusable, state) and implements `Draw(dst *image.NRGBA)`. Draw always paints
in canvas coordinates; the screen hands it a sub-image clipped to the damaged
rectangle, so a widget never needs to know what is being repainted. Optional
interfaces add behavior: `KeyHandler`, `PointerHandler`, `Animator` (frames
for the terminal to loop while focused), `Extender` (art that bleeds outside
the shape, such as glow).

States: `Idle`, `Focus`, `Pressed`, `Disabled`.

### Art and treatments

`Skin` holds one image per state, drawn at the shape's origin. A state left nil
is derived from Idle when the skin is built. Treatments, all pure functions
over images and masks:

- `RimGlow(mask, colour, inner, outer)`: lights the inside edge of a mask and
  haloes its outside, using a chamfer distance transform (linear time).
- `Tint(img, hue, saturation, lightness)`: HSL shift that keeps alpha, for a
  splotch that turns from dried brown to fresh crimson on focus.
- `Sweep(mask, colour, frames)` and `Drip(mask, colour, frames)`: overlay
  animation frames, transparent outside the effect, ready for `Animate`.
- `Sheet` tiles: `SkinFromSheet(sheet, tile, cols)` slices a sprite sheet row.

### Focus

- Tab / BackTab follow `Node.Order`, then insertion order.
- Arrows move to the nearest focusable widget whose centre lies in that
  direction, scored by distance along the axis plus twice the cross-axis
  offset. `Node.Neighbors` overrides any direction.
- `Node.Hotkey` focuses and activates (case-insensitive).
- Pointer hover moves focus to the widget under it (as menus do today).
- Focus changes damage only the old and new widgets' extents.

### Pointer

`Pointer{Kind: Move|Press|Drag|Release|Wheel, At, Wheel}`. A press captures
the widget under it; drags and the release go to that widget even outside
its shape. Without drag tracking the terminal sends no release, so buttons
activate on press and show their Pressed art until the next event.

### Widgets

- `Button`: skin, optional label (any font), hotkey. Enter, Space, hotkey or
  click emits `Activate`.
- `Toggle`: on/off; drawn procedurally (track + knob) or from on/off skins.
  Emits `Change`.
- `ScrollPane`: word-wrapped text (`wrap.Measure` with font advances), wheel,
  thumb or content drag, Up/Down/PgUp/PgDn/Home/End.
- `TextField`: pixel caret, insertion, Backspace/Delete/Left/Right/Home/End,
  click to place the caret, horizontal scrolling, max length, optional mask
  rune. Enter emits `Submit`. Its caret blink is an `Animator`.
- `Label`, `Picture`: static, not focusable.
- `Form`: lays out labelled fields in a column inside a rectangle, collects
  `Values()`.
- `Dialog`: a panel (nine-slice or procedural) with title, body and children.
  `Screen.Open(d)` pushes it as a modal layer: the backdrop is shaded, focus
  and hits are confined to it, Escape emits `Cancel`. `Screen.Close()` pops.

### Text

`widget.Font` wraps an `opentype.Font` parsed from any TTF/OTF the game
supplies, caching faces by pixel size. `Font.Face(px)`, `Measure`, `DrawText`
and `DrawTextCentered` are the whole surface. `DefaultFont()` uses Go Regular
from x/image so examples need no assets.

### Screen API

```go
s := widget.NewScreen(background)        // raster size = background size
s.Add(widgets...)                        // z order = add order
res := s.Key(k)                          // Result{Actions, Damage}
res := s.Pointer(p)
s.Open(dialog); s.Close()
s.Focus(w); s.Focused()
raster, damage := s.Paint()              // repaint dirty rects only
frames, gap := s.Animation()             // focused widget's loop, if any
s.Describe()                             // labels/hotkeys for non-Kitty
s.Activate(w)                            // run a widget picked elsewhere
s.Sink = &damage                         // also feed a kitty.Damage list
```

Mutations (`SetDisabled`, `SetText`, `Open`, ...) mark damage too, so a
host loop is: event → `Paint` → present damage → restart animation.

## Demo

`widget` gets an example test and `tools/widget-demo` writes PNGs of a screen
with a splotch-shaped button, an axe-shaped button, a toggle, a scroll pane,
a text field and a dialog, in each state.

## Out of scope

Changing `kitty.Frame` or `KittyCanvas` diffing; layout engines beyond
`Form`'s column; rich text.
