package scene

import (
	"strconv"
	"strings"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Features is what of the add-on API the device the add-on is connected to takes beyond what every
// device speaking API level 1 with the screen capability does. The add-on is built against a newer
// addonapi than some devices run: the daemon reads every message strictly (addonapi.Unmarshal refuses a
// key its struct has no field for), so a field an older daemon does not know is not ignored there, it
// fails the whole scene.set.
//
// What differs between the TECHO5 releases a Show may run, for what this add-on sends:
//
//   - v1.6.58 added Section.Color (addonapi.SectionColors). Before it a section with "color" is refused
//     as bad_request ("scene.set's arguments do not read: json: unknown field \"color\""), and headings
//     are drawn in the theme's accent.
//   - v1.6.58 added WebP to image.put and to image blocks. This add-on only ever puts JPEGs
//     (images.Prepare), which every release takes, so nothing changes there.
//   - v1.6.60 added a list's spacing (the padding around each item; before it "a list has no spacing" is
//     refused as bad_request) and draws a list row's MDI icon icon-sized rather than a button tall. Before
//     it the checkbox rows go back to a box character before the words (BoxOpen, BoxChecked), so they
//     stay a line tall there too.
//   - The upstream PR addon-bar-chips (#861, not in a release yet) adds a page's chips for its name
//     bar (Block.Bar). Before it a scene with "bar" is refused as bad_request ("json: unknown field
//     \"bar\""), and the view chips lead the view's first row as before.
//   - v1.6.64 draws a button's or a chip's icon and label in its middle when a weight makes it wider
//     than they are (#862). Before it they are drawn from its start, nothing is refused, so only the
//     version tells: without it Back, Next and Start stay at their own widths (centered that way)
//     instead of native's (Features.CenterLabels).
//   - The upstream PR addon-dots (#863, not in a release yet) adds the dots block (BlockDots, its
//     "count"). Before it a scene with one is refused as bad_request ("json: unknown field
//     \"count\""), and the step page's dots are chips with dot icons, a window of layout.L.Dots.
//   - The small stepper (a stepper's size "small", as tall as a chip) is upstream PR #864
//     (addon-compact-stepper), in no release yet. Before it a stepper with a size is refused as bad_request ("the stepper servings
//     has no size"), and the servings are a stepper of the default size, a button tall.
//   - The line card (scene.set's "form": "line" for the card, the card as one line by the clock) is
//     upstream PR addon-card-line, in no release yet. Before it a scene.set with a form is refused as
//     bad_request ("scene.set's arguments do not read: json: unknown field \"form\""), and the card is
//     the card: a box along the foot under the add-on's name.
//   - Everything else it uses (the block types, the icon/row/stepper rules, the limits, hello's welcome,
//     the ops) is the same in v1.6.55, v1.6.58 and v1.6.60; screen.hold, voice and ha.* came in v1.6.58
//     and are not used.
type Features struct {
	// SectionColors is whether a list section may name a heading color.
	SectionColors bool
	// ListSpacing is whether a list may have a spacing, and its rows' icons are drawn icon-sized.
	ListSpacing bool
	// BarChips is whether a page's root may hand the name bar its view chips (Block.Bar).
	BarChips bool
	// CenterLabels is whether a chip a weight makes wider than its label has the label in its middle, so
	// Back, Next and Start may have native's widths.
	CenterLabels bool
	// Dots is whether the page dots may be the dots block (api.BlockDots), else chips.
	Dots bool
	// SmallStepper is whether a stepper may be small (api.SizeSmall), a chip's height.
	SmallStepper bool
	// CardLine is whether the card may be set as a line (api.FormLine, CardLine).
	CardLine bool
}

// Full is every feature: a device with the five #720 changes (the name bar's chips, centered wide labels,
// the dots block, the small stepper and the line card). Only centered wide labels are in a release
// (v1.6.64); the others are taken by a development build that has them.
var Full = Features{SectionColors: true, ListSpacing: true, BarChips: true, CenterLabels: true, Dots: true,
	SmallStepper: true, CardLine: true}

// Next is a device on the first TECHO5 release with the name bar's chips (#861), the dots block (#863)
// and the small stepper (#864): every feature but the line card, which is not a pull request yet. That
// release is not out, so FeaturesFor gives Next to no version yet; once its number is known, a case for
// it above v1.6.64's is all that changes here. Until then it is the level the scenes are checked at
// against a build of upstream main with #861 and #864 (test/compat, CI), and the level of the README's
// one-line pictures.
var Next = Features{SectionColors: true, ListSpacing: true, BarChips: true, CenterLabels: true, Dots: true,
	SmallStepper: true}

// V1664 is a device on v1.6.64 or later, up to the release that brings the rest of the #720 changes:
// centered wide labels (#862), but no name bar chips, dots block, small stepper or line card.
var V1664 = Features{SectionColors: true, ListSpacing: true, CenterLabels: true}

// V1660 is a device on v1.6.60 to v1.6.63.
var V1660 = Features{SectionColors: true, ListSpacing: true}

// V1658 is a device on v1.6.58 or v1.6.59: section colors, but no list spacing.
var V1658 = Features{SectionColors: true}

// Legacy is a device before v1.6.58 (v1.6.55, say).
var Legacy = Features{}

// FeaturesFor is what a device whose welcome gives version (Device.Version, "v1.6.60", "1.6.58-rc1")
// takes. A release older than v1.6.58 gets neither feature, so nothing it would refuse is ever sent.
//
// A version that is missing or does not read as a release (a development build says
// "v0.0.0-dev") says nothing about the code, so it gets everything and is narrowed by what the daemon
// refuses (App.send): an older one refuses a section's color and a list's spacing as bad_request, and
// the add-on sends the scene again without. That is safe for the one thing a daemon draws differently
// without refusing, a row icon's size: icon-sized rows came in the same change as a list's spacing
// (v1.6.60), so a daemon that takes the spacing draws the checkbox icons a line tall, and one that
// refuses it gets the box characters.
func FeaturesFor(version string) Features {
	switch {
	case !release(version):
		return Full
	case atLeast(version, 1, 6, 64):
		// TODO: the release with #861, #863 and #864 gets Next, in a case of its own above this one; the
		// line card's release, Full.
		return V1664
	case atLeast(version, 1, 6, 60):
		return V1660
	case atLeast(version, 1, 6, 58):
		return V1658
	}
	return Legacy
}

// release is whether version reads as a stamped release (major.minor.patch, not 0.0.0).
func release(version string) bool { return atLeast(version, 0, 0, 1) }

// atLeast is whether version reads as major.minor.patch (an optional leading v, anything after the
// patch number ignored) and is at least the one given.
func atLeast(version string, major, minor, patch int) bool {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return false
	}
	// The patch may carry a suffix ("58-rc1", "58+house"): its leading digits are the number.
	p := parts[2]
	end := 0
	for end < len(p) && p[end] >= '0' && p[end] <= '9' {
		end++
	}
	parts[2] = p[:end]
	var n [3]int
	for i, s := range parts {
		x, err := strconv.Atoi(s)
		if err != nil || x < 0 {
			return false
		}
		n[i] = x
	}
	if n == [3]int{0, 0, 0} {
		return false // v0.0.0-dev: a build with no release stamped in
	}
	switch {
	case n[0] != major:
		return n[0] > major
	case n[1] != minor:
		return n[1] > minor
	}
	return n[2] >= patch
}

// Adapt is root as a device with f takes it: a copy, with what f lacks taken out. With every feature
// it is root itself.
func Adapt(root api.Block, f Features) api.Block {
	if f == Full {
		return root
	}
	b := root.Clone()
	if !f.BarChips && len(b.Bar) > 0 {
		// The view chips as a row of their own over the page, as the daemon draws them where the bar has
		// no room: only for a scene already built with them, as PageFor builds none for such a device.
		r := api.Row(b.Bar...)
		r.Spacing = "small"
		b.Children = append([]api.Block{r}, b.Children...)
		b.Bar = nil
	}
	adapt(&b, f)
	return b
}

func adapt(b *api.Block, f Features) {
	if !f.SmallStepper && b.Type == api.BlockStepper {
		b.Size = ""
	}
	if !f.ListSpacing {
		if b.Type == api.BlockList {
			b.Spacing = ""
		}
		unbox(b)
	}
	for i := range b.Children {
		adapt(&b.Children[i], f)
	}
	for s := range b.Sections {
		if !f.SectionColors {
			b.Sections[s].Color = ""
		}
		for i := range b.Sections[s].Items {
			adapt(&b.Sections[s].Items[i], f)
		}
	}
}

// unbox turns a checkbox row (boxed) into the box character before its words, for a device that draws a
// row's icon a button tall.
func unbox(b *api.Block) {
	box := ""
	switch b.Icon {
	case IconBoxOpen:
		box = BoxOpen
	case IconBoxChecked:
		box = BoxChecked
	default:
		return
	}
	if b.Type != api.BlockRow || len(b.Children) == 0 || b.Children[0].Type != api.BlockText {
		return
	}
	b.Icon = ""
	b.Children[0].Text = box + " " + b.Children[0].Text
}

// RefusedForColor is whether err is a daemon's refusal of a section color it does not know: an older
// daemon than the welcome's version said (a development build stamped with a newer number), so the add-on
// drops the colors for the rest of the connection.
func RefusedForColor(err error) bool {
	return err != nil && strings.Contains(err.Error(), `unknown field "color"`)
}

// RefusedForBar is whether err is a daemon's refusal of the name bar's chips it does not know: one
// before them although its welcome said otherwise, so the add-on drops them for the rest of the
// connection.
func RefusedForBar(err error) bool {
	return err != nil && strings.Contains(err.Error(), `unknown field "bar"`)
}

// RefusedForDots is whether err is a daemon's refusal of the dots block it does not know (its "count"):
// one before it although its welcome said otherwise, so the add-on sends chip dots for the rest of the
// connection.
func RefusedForDots(err error) bool {
	return err != nil && strings.Contains(err.Error(), `unknown field "count"`)
}

// RefusedForSpacing is whether err is a daemon's refusal of a list's spacing ("a list has no spacing",
// "the list shop_a has no spacing"): one older than v1.6.60 although its welcome said otherwise, so the
// add-on drops list spacing (and the checkbox icons) for the rest of the connection.
func RefusedForSpacing(err error) bool {
	if err == nil {
		return false
	}
	e := err.Error()
	return strings.Contains(e, "list") && strings.HasSuffix(strings.TrimSpace(e), "has no spacing")
}

// RefusedForStepperSize is whether err is a daemon's refusal of a stepper's size ("the stepper servings
// has no size"): one without the small stepper although its welcome did not say so (a build with no
// release stamped in), so the add-on sends its steppers at the default size for the rest of the
// connection.
func RefusedForStepperSize(err error) bool {
	if err == nil {
		return false
	}
	e := err.Error()
	return strings.Contains(e, "stepper") && strings.HasSuffix(strings.TrimSpace(e), "has no size")
}

// RefusedForForm is whether err is a daemon's refusal of a card's form (scene.set's arguments with an
// unknown field "form"): one without the line card although its welcome did not say so (a build with no
// release stamped in), so the add-on sends the card it has always been for the rest of the connection.
func RefusedForForm(err error) bool {
	return err != nil && strings.Contains(err.Error(), `unknown field "form"`)
}

// CardForm is the form the card is sent in with f: api.FormLine with the line card, else none.
func CardForm(f Features) string {
	if f.CardLine {
		return api.FormLine
	}
	return ""
}
