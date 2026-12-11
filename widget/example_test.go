package widget_test

import (
	"fmt"
	"image"
	"image/color"

	"github.com/pridkett/bbs-common/input"
	"github.com/pridkett/bbs-common/widget"
)

// A game builds a screen once, then feeds it events and presents the
// rectangles Paint returns.
func Example() {
	bg := image.NewNRGBA(image.Rect(0, 0, 320, 200))
	s := widget.NewScreen(bg)

	// A triangular button: clicks in its bounding box's empty half miss.
	shape := widget.Polygon(image.Pt(20, 20), image.Pt(140, 20), image.Pt(20, 120))
	fight := widget.NewButton("fight", shape, widget.PlainSkin(shape, color.NRGBA{120, 10, 10, 255}, color.NRGBA{255, 90, 60, 255}))
	fight.Label, fight.Hotkey = "Fight", 'F'
	gore := widget.NewToggle("gore", "Gore", image.Rect(180, 20, 300, 44), false)
	s.Add(fight, gore)
	_, damage := s.Paint() // the first paint covers the screen
	fmt.Println("first paint:", damage)

	r := s.Pointer(widget.Pointer{Kind: widget.Press, At: image.Pt(120, 100)})
	fmt.Println("miss:", len(r.Actions))
	r = s.Key('f')
	fmt.Println(r.Actions[0].Kind, r.Actions[0].ID)
	r = s.Key(input.KeyRight)
	r = s.Key(input.KeyEnter)
	fmt.Println(r.Actions[0].Kind, r.Actions[0].ID, r.Actions[0].Value)
	_, damage = s.Paint()
	fmt.Println("repainted rectangles:", len(damage))
	// Output:
	// first paint: [(0,0)-(320,200)]
	// miss: 0
	// activate fight
	// change gore on
	// repainted rectangles: 2
}
