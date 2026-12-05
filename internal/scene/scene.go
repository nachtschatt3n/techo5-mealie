// Package scene builds the Meals add-on's page and card from a model.Snapshot: pure functions from data
// to addonapi blocks, with no I/O, no clock (the snapshot's Now) and no globals, so what the device
// draws, what scenedump writes and what the tests check are the same scene.
package scene

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/text"
)

// Icons the page uses (Material Design Icons, as the native page draws them).
const (
	IconLoading     = "mdi:timer-sand"
	IconToken       = "mdi:key-alert-outline"
	IconHTTPS       = "mdi:lock-alert-outline"
	IconUnreachable = "mdi:cloud-off-outline"
	IconSetup       = "mdi:cog-outline"
	IconCart        = "mdi:cart-outline"
	IconCalendar    = "mdi:calendar-blank-outline"
	IconRecipe      = "mdi:silverware-fork-knife"
	IconNote        = "mdi:note-text-outline"
	IconChevronDown = "mdi:chevron-down"
	IconMore        = "mdi:chevron-double-down"
	IconPlay        = "mdi:play"
	IconRunning     = "mdi:timer-outline"
	IconDone        = "mdi:check"
	IconDot         = "mdi:circle-medium" // chip page dots (no dots block): the page the cook is on, native's 8-unit dot
	IconDotSmall    = "mdi:circle-small"  // the others, native's 5-unit dot
	// A ticked line's leading icon: since v1.6.60 a list row's MDI icon is icon-sized, so the row stays a
	// line tall (and at least a chip, for the finger).
	IconBoxOpen    = "mdi:checkbox-blank-outline"
	IconBoxChecked = "mdi:checkbox-marked"
)

// PhotoName is the name the recipe's photo is put under.
const PhotoName = "photo"

// Boxes a ticked line starts with on a device before v1.6.60 (Adapt), in place of the checkbox icon: there
// a list row with an icon is drawn a button tall, half again a line of words. They are characters of the
// screen's Go font, which every font the daemon offers falls back to (lib/fonts Face), so they are drawn
// whatever font is chosen; both are outside the emoji blocks, so no emoji font is ever fetched for them.
const (
	BoxOpen    = "□" // U+25A1 WHITE SQUARE
	BoxChecked = "■" // U+25A0 BLACK SQUARE
	FoldClosed = "►" // U+25BA, the Done block folded
	FoldOpen   = "▼" // U+25BC, unfolded
)

// ListSpacing is the padding around each item of every list the add-on builds: "small", tighter than the
// daemon's normal, as the native page's rows are (v1.6.60, #720).
const ListSpacing = "small"

// list is a list of the sections at ListSpacing.
func list(secs ...api.Section) api.Block {
	l := api.List(secs...)
	l.Spacing = ListSpacing
	return l
}

// boxed is r with the checkbox icon for checked or not leading it.
func boxed(r api.Block, checked bool) api.Block {
	r.Icon = IconBoxOpen
	if checked {
		r.Icon = IconBoxChecked
	}
	return r
}

// Page is the page for the snapshot, in lang ("en" or "de"), for a device with every feature (Full).
func Page(s model.Snapshot, lang string) api.Block { return PageFor(s, lang, Full) }

// PageFor is the page for a device with f. With the name bar's chips (f.BarChips) the view chips go
// there, after the add-on's name, as the native page has them, and cost the views no row: the daemon
// draws them as a row over the page itself where they do not fit in the bar (upright, a long name).
// Without, on a landscape screen they lead the view's first row (the Shopping header, the recipe's name,
// the Plan's own row) rather than taking a row of their own; upright, where the width is short, they
// are a row over the view.
func PageFor(s model.Snapshot, lang string, f Features) api.Block {
	if f.BarChips {
		root := pageOf(s, lang, nil, nil, f)
		root.Bar = ViewChips(s, lang)
		return root
	}
	var kids []api.Block
	chips := ViewChips(s, lang)
	if !s.Layout.Landscape() {
		kids = append(kids, Switcher(s, lang))
		chips = nil
	}
	return pageOf(s, lang, chips, kids, f)
}

// pageOf is the page's root: kids, then the view, its first row led by chips when there are any.
func pageOf(s model.Snapshot, lang string, chips, kids []api.Block, f Features) api.Block {
	switch {
	case !s.Configured:
		kids = append(kids, top(chips)...)
		kids = append(kids, State(IconSetup, text.T(lang, "addon_not_set_up"), false, lang)...)
	case s.View == model.Plan:
		kids = append(kids, Plan(s, lang, chips)...)
	case s.View == model.Cooking:
		kids = append(kids, Cooking(s, lang, chips, f)...)
	default:
		kids = append(kids, Shopping(s, lang, chips)...)
	}
	root := api.Column(kids...)
	root.Spacing = "small"
	return root
}

// ViewChips are the view chips: Shopping, Plan, and Cooking while a recipe is open, the view on the
// page selected.
func ViewChips(s model.Snapshot, lang string) []api.Block {
	chip := func(v model.View, key string) api.Block {
		c := api.Chip(PrefixView+string(v), text.T(lang, key), "")
		c.Selected = s.View == v
		return c
	}
	kids := []api.Block{chip(model.Shopping, "meals_shopping"), chip(model.Plan, "meals_plan")}
	if s.CookShown {
		kids = append(kids, chip(model.Cooking, "meals_cooking"))
	}
	return kids
}

// Switcher is the view chips as a row of their own, the page's first child upright.
func Switcher(s model.Snapshot, lang string) api.Block {
	r := api.Row(ViewChips(s, lang)...)
	r.Spacing = "small"
	return r
}

// top is a view's first row on a landscape screen: the view chips, then rest; nothing upright (chips
// nil) when rest is empty.
func top(chips []api.Block, rest ...api.Block) []api.Block {
	if len(chips) == 0 && len(rest) == 0 {
		return nil
	}
	r := api.Row(lead(chips, rest...)...)
	r.Spacing = "small"
	return []api.Block{r}
}

// lead is the view chips, a spacer setting them apart from what follows (the view's own name, list chip
// and words), then rest; rest alone with no chips.
func lead(chips []api.Block, rest ...api.Block) []api.Block {
	if len(chips) == 0 {
		return rest
	}
	out := slices.Clone(chips)
	if len(rest) > 0 {
		out = append(out, api.Spacer())
	}
	return append(out, rest...)
}

// State is the page of a view that has no data (meals_draw.go mealsState): an icon and the words, and
// a Retry button for a failure Retry can help. A row with an icon is only allowed as a list's item, so
// the icon and the words are a one-item list.
func State(icon, words string, retry bool, lang string) []api.Block {
	row := api.Row(Text(words, api.SizeBody))
	row.Icon = icon
	out := []api.Block{withWeight(api.List(api.Section{Items: []api.Block{row}}), 1)}
	if retry {
		out = append(out, api.Row(api.Spacer(), api.Button(IDRetry, text.T(lang, "meals_retry"), "")))
	}
	return out
}

// problem is the icon, the words and whether Retry shows for a failure (mealsProblem).
func problem(err error, lang string) (string, string, bool) {
	switch model.ProblemOf(err) {
	case model.TokenRefused:
		return IconToken, text.T(lang, "meals_token_refused"), false
	case model.UseHTTPS:
		return IconHTTPS, text.T(lang, "meals_use_https"), false
	}
	return IconUnreachable, text.T(lang, "meals_unreachable"), true
}

// feedState is the state page of a feed with no data, or nothing when it has some.
func feedState(f model.FeedSnap, lang string) ([]api.Block, bool) {
	if f.Loaded {
		return nil, false
	}
	if f.Err != nil {
		icon, words, retry := problem(f.Err, lang)
		return State(icon, words, retry, lang), true
	}
	return State(IconLoading, text.T(lang, "meals_loading"), false, lang), true
}

// Offline is the line over data whose last refresh failed: "Offline, as of 9:30 AM", or the token or
// https sentence, in small words (two lines at most) with no card around it. Nil when the last refresh
// worked.
func Offline(f model.FeedSnap, s model.Snapshot, lang string) []api.Block {
	if !f.Loaded || f.Err == nil {
		return nil
	}
	words := text.T(lang, "meals_offline_as_of", text.Clock(f.Fetched.In(s.Now.Location()), s.Hour12))
	if _, sentence, retry := problem(f.Err, lang); !retry {
		words = sentence
	}
	return []api.Block{withID(lines(Text(words, api.SizeSmall), 2), IDOffline)}
}

// Text is a text block of words, cleaned of what the device refuses (text.Clean) and cut to what a text
// may hold.
func Text(words, size string) api.Block {
	b := api.Text(cut(text.Clean(words, true), api.MaxText))
	if size != api.SizeBody {
		b.Size = size
	}
	return b
}

func bold(b api.Block) api.Block         { b.Bold = true; return b }
func lines(b api.Block, n int) api.Block { b.MaxLines = n; return b }
func align(b api.Block, a string) api.Block {
	b.Align = a
	return b
}
func withWeight(b api.Block, w float64) api.Block { b.Weight = w; return b }
func withID(b api.Block, id string) api.Block     { b.ID = id; return b }

// cut is s held to n characters, the last an ellipsis when it was longer.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// Label is words on one line held to a button's or chip's 40 characters.
func Label(s string) string { return cut(text.Clean(s, false), api.MaxBlockLabel) }

// Heading is words on one line held to a section heading's 64 characters.
func Heading(s string) string { return cut(text.Clean(s, false), api.MaxLabel) }

// SectionColor maps a Mealie label's hex color to the nearest of the six hues a section heading may be
// drawn in (amber, sky, green, rose, violet, teal); gray, a missing color, or one with little saturation
// (under 0.2) is dim. Native draws the label's own hex as a dot; the add-on cannot name a color.
func SectionColor(hex string) string {
	r, g, b, ok := parseHex(hex)
	if !ok {
		return "dim"
	}
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	if mx == 0 || (mx-mn)/mx < 0.2 {
		return "dim"
	}
	var h float64
	d := mx - mn
	switch mx {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	hues := []struct {
		name string
		deg  float64
	}{{"rose", 350}, {"amber", 40}, {"green", 120}, {"teal", 175}, {"sky", 205}, {"violet", 280}}
	best, bestD := "dim", 361.0
	for _, c := range hues {
		dd := math.Abs(h - c.deg)
		dd = math.Min(dd, 360-dd)
		if dd < bestD {
			best, bestD = c.name, dd
		}
	}
	return best
}

func parseHex(s string) (r, g, b float64, ok bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return float64(v>>16&0xff) / 255, float64(v>>8&0xff) / 255, float64(v&0xff) / 255, true
}

// Card is the card over the clock: tonight's recipe and how much is left to buy, when either is known.
// ok is false when there is nothing to say, and the card is cleared.
func Card(s model.Snapshot, lang string) (api.Block, bool) {
	var kids []api.Block
	if s.Tonight != "" {
		kids = append(kids, lines(bold(Text(cut(text.T(lang, "addon_tonight", s.Tonight), api.MaxCardText), api.SizeBody)), 2))
	}
	if s.Shop.Loaded && s.Shop.ToBuy > 0 {
		kids = append(kids, lines(Text(text.T(lang, "meals_to_buy", s.Shop.ToBuy), api.SizeSmall), 1))
	}
	if len(kids) == 0 || !s.Configured {
		return api.Block{}, false
	}
	return api.Column(kids...), true
}

// CardLine is the card as one line by the clock (api.FormLine): tonight's recipe in bold and how much is
// left to buy, small, side by side, each one line, the device's to cut. The device puts the add-on's mark
// before them, where the card has its name. ok is false as for Card.
func CardLine(s model.Snapshot, lang string) (api.Block, bool) {
	var kids []api.Block
	if s.Tonight != "" {
		kids = append(kids, bold(Text(cut(oneLine(text.T(lang, "addon_tonight", s.Tonight)), api.MaxCardText), api.SizeBody)))
	}
	if s.Shop.Loaded && s.Shop.ToBuy > 0 {
		kids = append(kids, Text(oneLine(text.T(lang, "meals_to_buy", s.Shop.ToBuy)), api.SizeSmall))
	}
	if len(kids) == 0 || !s.Configured {
		return api.Block{}, false
	}
	return api.Row(kids...), true
}

// oneLine is words with their line breaks and runs of spaces made single spaces: a line card's words
// have no line break.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// isOne is whether the servings read as one serving.
func isOne(v float64) bool { return math.Abs(v-1) < 1e-9 }

func servingsUnit(v float64, lang string) string {
	key := "meals_servings"
	if isOne(v) {
		key = "meals_serving"
	}
	return strings.TrimSpace(strings.Replace(text.T(lang, key), "%s", "", 1))
}

// stepperUnit is the servings stepper's unit: servings when the recipe says how many it makes ("4 servings"),
// else the scale in halves ("1.5 x").
func stepperUnit(c model.CookSnap, lang string) string {
	if c.HasBase {
		return servingsUnit(c.Value, lang)
	}
	return "x"
}

// Servings is the servings stepper (servings), small: as tall as a chip (46 units, 61 px on the Show 8)
// rather than a button (60, 80 px), so the ingredients keep the room. The device draws − at the least
// and + at the most faint; a tap moves the number one step of the model's (Cook.Bounds), and the add-on
// takes it to whole servings (or halves) as the native page does and patches the stepper to that.
func Servings(c model.CookSnap, lang string) api.Block {
	b := api.Stepper(IDServings, "", c.Value, c.Min, c.Max, c.StepBy, stepperUnit(c, lang))
	b.Size = api.SizeSmall
	return b
}

func sprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }
