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
| [`kitty`](kitty) | Kitty graphics: probes a caller's terminal without losing keystrokes typed meanwhile, and encodes images and PNG uploads. |
| [`tap`](tap) | The complete-clip profile of the terminal audio protocol: capabilities, clip limits and the upload, play and delete sequences. |
| [`doorctx`](doorctx) | The launch context a BBS hands a door game: caller, time left, terminal size, Kitty, audio and simulated baud rate. |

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

Drawn widgets (boxes, dialogs, forms) are planned next.

## License

MIT. See [LICENSE](LICENSE).
