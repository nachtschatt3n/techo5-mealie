// Package layout is the native Meals page's layout classes (meals_draw.go mealsClassOf) from the size
// hello gives, and the few numbers per class the add-on's scenes use.
package layout

// Class is how the page is laid out.
type Class int

const (
	// Short is a landscape screen under 520 units tall: the Show 5.
	Short Class = iota
	// Tall is a landscape screen 520 units tall or more: the Show 8, the Skylight.
	Tall
	// Portrait is a screen held upright.
	Portrait
)

func (c Class) String() string {
	switch c {
	case Tall:
		return "tall"
	case Portrait:
		return "portrait"
	}
	return "short"
}

// L is one screen's layout.
type L struct {
	Class Class
	W, H  int
	// DescLines is how many lines of the recipe's description the overview shows.
	DescLines int
	// Dots is the page dots' room in the step page's foot, in dots: native's room for them (cookDots, 56
	// units each between Back and Next) holds four in a landscape step's right pane, and the add-on keeps
	// seven upright, where the foot is the screen's width. Chip dots are a window of this many; the host's
	// dots block (scene.Features.Dots) shows as many as fit its room.
	Dots int
	// PlanWindow is how many day cards the landscape plan shows side by side.
	PlanWindow int
	// PhotoW and PhotoH are the pixels the recipe's photo is cut to: the overview's 370 by 208 units
	// box on a landscape screen, the full width by 400 units upright.
	PhotoW, PhotoH int
}

// Units is how many Show 5 units a landscape screen's width is: always 960.
const Units = 960

// Of is the layout of a screen w by h pixels. A screen hello does not size (0 by 0) is a Show 8.
func Of(w, h int) L {
	if w <= 0 || h <= 0 {
		w, h = 1280, 800
	}
	l := L{W: w, H: h, Dots: 7, PlanWindow: 3, DescLines: 3}
	switch {
	case h > w:
		l.Class = Portrait
		l.PhotoW, l.PhotoH = w, 400*w/Units
	case h*Units/w >= 520:
		l.Class = Tall
		l.Dots = 4
		l.DescLines = 6
		l.PhotoW, l.PhotoH = 370*w/Units, 208*w/Units
	default:
		l.Class = Short
		l.Dots = 4
		// Under the photo and the servings the Show 5's left column has room for two lines.
		l.DescLines = 2
		l.PhotoW, l.PhotoH = 370*w/Units, 208*w/Units
	}
	return l
}

// Landscape is whether the page is laid out sideways (Short or Tall).
func (l L) Landscape() bool { return l.Class != Portrait }

// Sizes are the screens the add-on is drawn on in tests and by scenedump.
var Sizes = map[string][2]int{"show5": {960, 480}, "show8": {1280, 800}, "portrait": {800, 1280}}
