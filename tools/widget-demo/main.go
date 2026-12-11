// Command widget-demo renders a sample screen built with package widget to
// PNG files, one per interesting state, so the art can be checked by eye:
//
//	go run ./tools/widget-demo -out /tmp/widgets
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"

	"github.com/pridkett/bbs-common/input"
	"github.com/pridkett/bbs-common/widget"
)

func main() {
	out := flag.String("out", "widget-demo", "directory for the PNG files")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	d := build()
	save := func(name string) {
		raster, _ := d.screen.Paint()
		write(filepath.Join(*out, name), raster)
	}
	step := func(name string, r widget.Result) {
		for _, a := range r.Actions {
			fmt.Printf("%-24s %s %s %s\n", name, a.Kind, a.ID, a.Value)
		}
		save(name)
	}

	save("01-idle.png")
	step("02-splotch-focus.png", d.screen.Pointer(widget.Pointer{Kind: widget.Move, At: image.Pt(150, 190)}))
	step("03-splotch-pressed.png", d.screen.Pointer(widget.Pointer{Kind: widget.Press, At: image.Pt(150, 190)}))
	d.screen.Pointer(widget.Pointer{Kind: widget.Release, At: image.Pt(150, 190)})
	step("04-axe-focus.png", d.screen.Key(input.KeyRight))
	step("05-toggle-on.png", d.screen.Key('G')) // the Gore toggle's hotkey
	d.axe.SetDisabled(true)
	step("06-axe-disabled.png", d.screen.Key(input.KeyDown))
	d.axe.SetDisabled(false)
	d.screen.FocusID("lore")
	d.screen.Key(input.KeyPgDn)
	step("07-scroll.png", d.screen.Pointer(widget.Pointer{Kind: widget.Wheel, At: image.Pt(600, 300), Wheel: 1}))
	d.screen.FocusID("name")
	for _, r := range "Grimbold" {
		d.screen.Key(input.Key(r))
	}
	d.screen.Key(input.KeyLeft)
	step("08-text-field.png", d.screen.Key(input.KeyLeft))
	d.screen.Open(d.dialog)
	step("09-dialog.png", d.screen.Key(input.KeyRight))
	step("10-dialog-closed.png", func() widget.Result { d.screen.Close(); return d.screen.Key(input.KeyNone) }())

	strip(filepath.Join(*out, "11-splotch-drip-frames.png"), d.splotch.Frames)
	strip(filepath.Join(*out, "12-axe-sweep-frames.png"), d.axe.Frames)
	frames, _ := d.screen.Animation()
	fmt.Println("focused animation frames:", len(frames))
}

type demo struct {
	screen        *widget.Screen
	splotch, axe  *widget.Button
	dialog        *widget.Dialog
	lore          *widget.ScrollPane
	name          *widget.TextField
	gore, sounds  *widget.Toggle
	quit, yes, no *widget.Button
}

func build() *demo {
	const w, h = 800, 480
	s := widget.NewScreen(stone(w, h))
	title := widget.Text{Size: 30, Ink: color.NRGBA{232, 196, 120, 255}}
	body := widget.Text{Size: 16, Ink: color.NRGBA{226, 218, 204, 255}}
	label := widget.Text{Size: 22, Ink: color.NRGBA{250, 240, 228, 255}}

	d := &demo{screen: s}
	s.Add(widget.NewLabel("title", image.Rect(40, 24, 760, 64), "The Cellar Beneath the Inn", title))

	// A blood splotch: an irregular blob with satellite drops, hit only
	// where there is blood.
	splotchMask := splotch(image.Pt(150, 190), 92)
	splotchArt := shade(splotchMask, color.NRGBA{112, 18, 14, 255}, color.NRGBA{58, 6, 6, 255}, image.Pt(130, 170), 110)
	d.splotch = widget.NewButton("fight", widget.AlphaShape(splotchMask, 0), widget.Treat(splotchArt, splotchMask, widget.Treatment{
		Rim: color.NRGBA{255, 90, 60, 255}, Inner: 4, Outer: 10, Hue: 4, Saturation: 1.3, Light: 1.45,
		PressedLight: 0.75, PressedOffset: image.Pt(0, 2),
	}))
	d.splotch.Label, d.splotch.Hotkey = "FIGHT", 'F'
	d.splotch.Text = label
	d.splotch.FocusInk = color.NRGBA{255, 236, 200, 255}
	d.splotch.LabelBox = image.Rect(90, 170, 210, 210)
	d.splotch.Frames = widget.Drip(splotchMask, color.NRGBA{150, 14, 10, 255}, 12, 3)

	// An axe: a curved blade and a haft, separate outlines of one shape.
	axeMask := axe(image.Pt(390, 190))
	axeArt := steel(axeMask, image.Pt(390, 190))
	d.axe = widget.NewButton("chop", widget.AlphaShape(axeMask, 0), widget.Treat(axeArt, axeMask, widget.Treatment{
		Rim: color.NRGBA{170, 220, 255, 255}, Inner: 3, Outer: 8, Light: 1.2, Saturation: 1.4, Hue: -10,
		PressedOffset: image.Pt(2, 2),
	}))
	d.axe.Label, d.axe.Hotkey = "CHOP", 'C'
	d.axe.Text = widget.Text{Size: 18, Ink: color.NRGBA{30, 24, 20, 255}}
	d.axe.LabelBox = image.Rect(395, 136, 465, 170)
	d.axe.Frames = widget.Sweep(axeMask, color.NRGBA{255, 255, 255, 170}, 10, 18)

	quitShape := widget.AlphaShape(widget.RoundRect(image.Rect(60, 380, 240, 430), 14), 0)
	d.quit = widget.NewButton("quit", quitShape, widget.PlainSkin(quitShape, color.NRGBA{52, 44, 40, 255}, color.NRGBA{232, 196, 120, 255}))
	d.quit.Label, d.quit.Hotkey, d.quit.Text = "Quit", 'Q', label

	d.gore = widget.NewToggle("gore", "Gore", image.Rect(300, 330, 470, 356), false)
	d.gore.Text, d.gore.Hotkey = body, 'G'
	d.sounds = widget.NewToggle("sound", "Sound", image.Rect(300, 372, 470, 398), true)
	d.sounds.Text, d.sounds.Hotkey = body, 'S'

	d.lore = widget.NewScrollPane("lore", image.Rect(520, 90, 760, 330), lore, body)
	d.name = widget.NewTextField("name", image.Rect(520, 360, 760, 400), body)
	d.name.Placeholder = "Your name"

	s.Add(d.splotch, d.axe, d.quit, d.gore, d.sounds, d.lore, d.name)

	d.dialog = widget.NewDialog("flee", image.Rect(220, 140, 580, 340), "Flee the cellar?", "The rats are many and your torch gutters. Running costs you the gold you found.")
	d.yes = widget.NewButton("flee.yes", widget.Rect(image.Rect(250, 280, 380, 320)), widget.PlainSkin(widget.Rect(image.Rect(250, 280, 380, 320)), color.NRGBA{110, 22, 18, 255}, color.NRGBA{255, 120, 80, 255}))
	d.yes.Label, d.yes.Hotkey, d.yes.Text = "Flee", 'Y', label
	noShape := widget.Rect(image.Rect(420, 280, 550, 320))
	d.no = widget.NewButton("flee.no", noShape, widget.PlainSkin(noShape, color.NRGBA{52, 44, 40, 255}, color.NRGBA{232, 196, 120, 255}))
	d.no.Label, d.no.Hotkey, d.no.Text = "Stay", 'N', label
	d.dialog.Add(d.yes, d.no)
	return d
}

const lore = "Long before the inn, the cellar was a crypt. The innkeeper's grandfather broke through its wall while digging for a second ale store and found the barrows of the Ash Kings, each sealed with a word nobody living can read.\n\nThe rats came after. They are larger than rats should be, and they do not flee from fire.\n\nAdventurers go down most nights. Fewer come back up, and the ones who do will not talk about the third door."

// stone is a dark, mottled background.
func stone(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			n := noise(x/6, y/6)*18 + noise(x, y)*6
			v := 26 + n - float64(y)*10/float64(h)
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = clamp(v+4), clamp(v), clamp(v-3), 255
		}
	}
	return img
}

func noise(x, y int) float64 {
	n := uint32(x)*374761393 + uint32(y)*668265263
	n = (n ^ n>>13) * 1274126177
	return float64(n&0xffff) / 0xffff
}

func clamp(v float64) uint8 { return uint8(max(0, min(255, v))) }

// splotch is a blob whose radius wobbles, with a spray of drops around it.
func splotch(c image.Point, r float64) *image.Alpha {
	var paths [][]widget.Vec
	blob := make([]widget.Vec, 72)
	for i := range blob {
		a := float64(i) * 2 * math.Pi / float64(len(blob))
		rr := r * (0.78 + 0.13*math.Sin(3*a+0.4) + 0.08*math.Sin(7*a+1.3) + 0.05*math.Sin(13*a))
		if i%9 == 4 { // a few tongues where the blood ran
			rr *= 1.22
		}
		blob[i] = widget.Vec{X: float32(float64(c.X) + rr*math.Cos(a)), Y: float32(float64(c.Y) + rr*0.72*math.Sin(a))}
	}
	paths = append(paths, blob)
	for _, d := range []struct{ a, dist, size float64 }{{0.3, 1.18, 9}, {1.9, 1.08, 6}, {2.8, 1.2, 7}, {4.1, 1.12, 5}, {5.2, 1.22, 8}, {5.9, 1.3, 4}} {
		cx := float64(c.X) + d.dist*r*math.Cos(d.a)
		cy := float64(c.Y) + d.dist*r*0.72*math.Sin(d.a)
		drop := make([]widget.Vec, 16)
		for j := range drop {
			a := float64(j) * 2 * math.Pi / 16
			drop[j] = widget.Vec{X: float32(cx + d.size*math.Cos(a)), Y: float32(cy + d.size*math.Sin(a))}
		}
		paths = append(paths, drop)
	}
	return widget.Fill(paths...)
}

// shade paints a mask with a radial gradient from a light centre.
func shade(mask *image.Alpha, light, dark color.NRGBA, centre image.Point, radius float64) *image.NRGBA {
	img := image.NewNRGBA(mask.Rect)
	for y := mask.Rect.Min.Y; y < mask.Rect.Max.Y; y++ {
		for x := mask.Rect.Min.X; x < mask.Rect.Max.X; x++ {
			a := mask.Pix[mask.PixOffset(x, y)]
			if a == 0 {
				continue
			}
			t := min(1, math.Hypot(float64(x-centre.X), float64(y-centre.Y))/radius)
			t = t*0.85 + noise(x, y)*0.15
			i := img.PixOffset(x, y)
			img.Pix[i] = uint8(float64(light.R)*(1-t) + float64(dark.R)*t)
			img.Pix[i+1] = uint8(float64(light.G)*(1-t) + float64(dark.G)*t)
			img.Pix[i+2] = uint8(float64(light.B)*(1-t) + float64(dark.B)*t)
			img.Pix[i+3] = a
		}
	}
	return img
}

// axe outlines a bearded axe head and haft around a point.
func axe(at image.Point) *image.Alpha {
	v := func(x, y float64) widget.Vec {
		return widget.Vec{X: float32(float64(at.X) + x), Y: float32(float64(at.Y) + y)}
	}
	haft := []widget.Vec{v(-6, -70), v(6, -70), v(10, 90), v(-2, 92)}
	var blade []widget.Vec
	blade = append(blade, v(4, -62), v(30, -60))
	// The cutting edge is an arc.
	for i := 0; i <= 16; i++ {
		a := -1.05 + float64(i)*2.1/16
		blade = append(blade, v(30+60*math.Cos(a)*0.9, -10+70*math.Sin(a)))
	}
	blade = append(blade, v(40, 48), v(26, 14), v(6, 6))
	return widget.Fill(haft, blade)
}

// steel colours the axe: a brushed blade and a wooden haft.
func steel(mask *image.Alpha, at image.Point) *image.NRGBA {
	img := image.NewNRGBA(mask.Rect)
	for y := mask.Rect.Min.Y; y < mask.Rect.Max.Y; y++ {
		for x := mask.Rect.Min.X; x < mask.Rect.Max.X; x++ {
			a := mask.Pix[mask.PixOffset(x, y)]
			if a == 0 {
				continue
			}
			i := img.PixOffset(x, y)
			dx := x - at.X
			var r, g, b float64
			if dx < 12 && dx > -8 && (y-at.Y > 8 || y-at.Y < -62) || dx <= 4 {
				grain := noise(x/2, y/9) * 30
				r, g, b = 96+grain, 62+grain*0.7, 36+grain*0.4
			} else {
				t := float64(dx-4) / 60
				shine := 70 * math.Exp(-math.Pow((t-0.75)*4, 2))
				brushed := noise(x, y/3) * 16
				r, g, b = 120+shine+brushed+t*20, 128+shine+brushed+t*20, 138+shine+brushed+t*24
			}
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = clamp(r), clamp(g), clamp(b), a
		}
	}
	return img
}

// strip lays frames side by side on a dark ground.
func strip(path string, frames []image.Image) {
	if len(frames) == 0 {
		return
	}
	var box image.Rectangle
	for _, f := range frames {
		box = box.Union(f.Bounds())
	}
	out := image.NewNRGBA(image.Rect(0, 0, box.Dx()*len(frames), box.Dy()))
	for i := 3; i < len(out.Pix); i += 4 {
		out.Pix[i-3], out.Pix[i-2], out.Pix[i-1], out.Pix[i] = 30, 26, 24, 255
	}
	for i, f := range frames {
		widget.Over(out, widget.Place(f, f.Bounds().Min.Sub(box.Min).Add(image.Pt(i*box.Dx(), 0))))
	}
	write(path, out)
}

func write(path string, img image.Image) {
	f, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}
