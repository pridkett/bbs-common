# Kitty theme packs

Use `theme.LoadFS(fsys, parents)` for an operator pack and
`theme.LoadBuiltin(fsys)` for a bundled base. A pack has a `theme.json`
manifest with version 1, name and optional `extends` key in the parents
map. A standalone pack needs a `frame.kitty.json` and its PNG. Child packs
inherit missing screens, pages, frame and optional TAP sounds.

A menu in `screens/<id>.kitty.json` can reuse the frame image.

```json
{
  "version": 1, "image": "@frame", "grid": {"columns": 80, "rows": 25},
  "regions": [
    {"kind":"text","id":"heading","source":"title","align":"center","color":"cyan",
     "bounds":{"column":4,"row":2,"width":72,"height":1}},
    {"kind":"list","id":"items","source":"unclaimed","columns":2,
     "bounds":{"column":4,"row":6,"width":72,"height":14}}
  ]
}
```

Use an adjacent PNG filename for custom art. Bounds are one-based cells.
Fit defaults to stretch. Use `"fit":"center"` for a fixed design. Text uses
a literal or a live title, subtitle, detail or prompt. Multi-row regions wrap.
A hotspot has bounds, a command key, one row of label bounds inside it,
and optional focus art matching the backdrop dimensions. The single list
receives all other choices. Leave room for its two footer rows and a margin.

Call `screen.Apply(profile, options, bank)` from a selector's Reflow after
checking graphics capability. Pass authorized choices in the options. A
theme cannot add commands. Use one kitty.Bank per buffer, invalidate it on
resets and remove placements on exit. Apply returns false for small terminals
or a page. Keep the original selector as the fallback.

For a page in `pages/<id>.kitty.json`, use only text regions. Pages also
accept the body source. Call Sidecar.Place, show the PNG with Bank.Show and
Placement.Backdrop, then write Sidecar.Render with a Text value. The host
owns navigation, paging, access checks, styling and fallback output.
