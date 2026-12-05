package scene

import (
	"math"
	"strings"
	"unicode/utf8"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/layout"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/text"
)

// Cooking is the Cooking view's body: loading, the gone page, the overview (step 0) or a step. On a
// landscape screen its first row is the view chips alone: the recipe's name is not repeated there, the
// cook has just tapped it.
func Cooking(s model.Snapshot, lang string, chips []api.Block, f Features) []api.Block {
	c := s.Cook
	switch {
	case c.Gone:
		// Back as the native page's accent pill, centered: at native's width (weights 5.5, 3, 5.5) where the
		// host centres a wide chip's label, else at its own width between two even spacers, so its label is
		// centred in it (such a host draws a chip's label from its start).
		back := api.Row(withWeight(api.Spacer(), 1), Primary(IDFinish, text.T(lang, "meals_back")), withWeight(api.Spacer(), 1))
		if f.CenterLabels {
			back = api.Row(withWeight(api.Spacer(), 5.5), withWeight(Primary(IDFinish, text.T(lang, "meals_back")), 3), withWeight(api.Spacer(), 5.5))
		}
		return append(append(top(chips), State(IconRecipe, text.T(lang, "meals_recipe_gone"), false, lang)...), back)
	case !c.Ready:
		if st, ok := feedState(c.FeedSnap, lang); ok {
			return append(top(chips), st...)
		}
		return append(top(chips), State(IconLoading, text.T(lang, "meals_loading"), false, lang)...)
	}
	out := top(chips)
	if c.Step == 0 {
		return append(out, Overview(s, lang, f)...)
	}
	return append(out, StepPage(s, lang, f)...)
}

// recipeName is the recipe's name in bold body words, held to n lines: a line of its own the size of
// the words it heads, not a title.
func recipeName(c model.CookSnap, n int) api.Block { return lines(bold(Text(c.Name, api.SizeBody)), n) }

// Photo is the recipe's photo put under PhotoName, or, while there is none, a card with the recipe's
// name (a row's icon is allowed only in a list, and an image cannot be an icon).
func Photo(c model.CookSnap) api.Block {
	if c.Photo != "" {
		b := api.ImageNamed(c.Photo)
		b.Fit = "cover"
		return b
	}
	return api.Card("rules", lines(align(Text(c.Name, api.SizeTitle), "center"), 2))
}

// Primary is the native page's accent pill (mealsPill lit: Start, Next, Finish): a selected chip, the only
// block the add-on API fills with the theme's accent. A button has no accent or primary style (addonapi
// Block: "there is no accept or decline color to give a block"), so a button would be the raised gray
// pill native uses for Back. A chip is 46 units tall, the native pill 64 (mealsTarget). It is given a
// weight for native's width only where the host centres a wide chip's label (Features.CenterLabels): an
// older host draws it from its start, so only a chip at its own width has it centred there.
func Primary(id, label string) api.Block {
	c := api.Chip(id, Label(label), "")
	c.Selected = true
	return c
}

// Secondary is the native page's plain pill (Back), a chip as Primary is, so the two in one foot are the
// same height.
func Secondary(id, label string) api.Block { return api.Chip(id, Label(label), "") }

// notScaled is the "Some amounts aren't scaled" line, when it applies.
func notScaled(c model.CookSnap, lang string) []api.Block {
	if !c.NotScaled {
		return nil
	}
	return []api.Block{Text(text.T(lang, "meals_not_scaled"), api.SizeSmall)}
}

// MaxIngredientLines is the most ingredient lines a page lists, the rest a "+N more" line, and
// MaxIngredientText the most characters of one (two lines show fewer): a recipe of hundreds of lines
// keeps the page well under the host's api.MaxBlocks and api.MaxScene.
//
// MaxIngredientBytes and MaxStepBytes hold the ingredients' and a step's words to bytes as well: 80
// lines of 160 characters is 13 KB in English but three times that in Chinese or Japanese, and with a
// long step's 8000 characters beside it would be over the 64 KB a scene may be. MaxIngredientSections is
// the most section headings the list has (a recipe of hundreds of headings and no lines would pass the
// line count).
const (
	MaxIngredientLines    = 80
	MaxIngredientText     = 160
	MaxIngredientBytes    = 16 << 10
	MaxIngredientSections = 20
	MaxStepBytes          = 16 << 10
)

// IngredientList is the ingredients, all of them in the recipe's order under its own sections (amber
// headings): plain words, two lines at most, not tappable, as native's. On a step page the lines the step
// uses are in bold, which stands in for native's scroll to them without listing them twice. Past
// MaxIngredientLines, "+N more".
func IngredientList(c model.CookSnap, lang string) api.Block {
	secs := []api.Section{{Items: []api.Block{}}}
	shown, total, size := 0, countLines(c), 0
	more := func() {
		last := &secs[len(secs)-1]
		last.Items = append(last.Items, lines(Text(text.T(lang, "addon_more_n", total-shown), api.SizeSmall), 1))
	}
each:
	for _, l := range c.Lines {
		var line string
		if l.Text != "" {
			line = cut(l.Text, MaxIngredientText)
		}
		if l.Text != "" && (shown >= MaxIngredientLines || size+len(line) > MaxIngredientBytes) {
			more()
			break
		}
		if l.Section != "" {
			h := Heading(l.Section)
			switch last := &secs[len(secs)-1]; {
			case len(secs) > 1 && len(last.Items) == 0:
				// A heading with no line under it gives way to the next.
				size += len(h) - len(last.Heading)
				last.Heading = h
			case len(secs) <= MaxIngredientSections:
				size += len(h)
				secs = append(secs, api.Section{Heading: h, Color: "amber", Items: []api.Block{}})
			default:
				// No room for another heading: the lines under it would show under the last one, so the
				// list ends here.
				if shown < total {
					more()
				}
				break each
			}
		}
		if l.Text != "" {
			shown++
			size += len(line)
			t := lines(Text(line, api.SizeBody), 2)
			t.Bold = l.Used
			secs[len(secs)-1].Items = append(secs[len(secs)-1].Items, t)
		}
	}
	if len(secs) > 1 && len(secs[0].Items) == 0 {
		secs = secs[1:]
	}
	return list(secs...)
}

// ingredients is the ingredient list under "Some amounts aren't scaled" when it shows, in a column of
// its own with an id, weighted to take the room left: a servings change, which rescales the lines and
// may bring the note, goes as one scene.patch of it, so the page's scrolls stay where they are (a new
// scene.set puts every list back at its top).
func ingredients(c model.CookSnap, lang string) api.Block {
	b := api.Column(append(notScaled(c, lang), withWeight(IngredientList(c, lang), 1))...)
	b.ID, b.Spacing = IDIngredients, "small"
	return withWeight(b, 1)
}

// startLabel is the overview's button: Start, or Finish for a recipe with no steps.
func nextLabel(c model.CookSnap, lang string) string {
	if c.Step >= c.Steps {
		return text.T(lang, "meals_finish")
	}
	if c.Step == 0 {
		return text.T(lang, "meals_start")
	}
	return text.T(lang, "meals_next")
}

// Overview is step 0. On a landscape screen the photo, the servings under it and the description on
// the left; on the right the ingredients from the top, and Start at the bottom right under them, as
// native's. Upright one column, the name under the photo.
func Overview(s model.Snapshot, lang string, f Features) []api.Block {
	c := s.Cook
	l := s.Layout
	desc := []api.Block{}
	if c.Desc != "" {
		desc = append(desc, lines(Text(c.Desc, api.SizeSmall), l.DescLines))
	}
	// Start at the foot's end: where the host centres a wide chip's label at native's width, cookStartW
	// (200) of the 932 units a landscape page has (weights 11 and 3), else at its own width.
	foot := api.Row(withWeight(api.Spacer(), 1), Primary(IDNext, nextLabel(c, lang)))
	if f.CenterLabels {
		foot = api.Row(withWeight(api.Spacer(), 11), withWeight(Primary(IDNext, nextLabel(c, lang)), 3))
	}
	if !l.Landscape() {
		kids := []api.Block{Photo(c), recipeName(c, 2)}
		kids = append(kids, desc...)
		kids = append(kids, Servings(c, lang))
		kids = append(kids, ingredients(c, lang), foot)
		return kids
	}
	// The servings between the photo and the description: the right column is the ingredients from the
	// top (under "Some amounts aren't scaled", when it shows), and the left one, as tall as the page below
	// the chips (Start is in the right one), keeps the description's lines.
	lc := api.Column(append([]api.Block{Photo(c), Servings(c, lang)}, desc...)...)
	lc.Spacing = "small"
	rc := api.Column(ingredients(c, lang), foot)
	rc.Spacing = "small"
	return []api.Block{withWeight(api.Row(withWeight(lc, 5), withWeight(rc, 7)), 1)}
}

// StepHeader is "Step 2 of 3", with the step's summary or section after " · ".
func StepHeader(c model.CookSnap, lang string) string {
	h := text.T(lang, "meals_step_of", c.Step, c.Steps)
	if c.Summary != "" {
		h += " · " + c.Summary
	}
	return h
}

// PillSlot is one timer of the step (pill_<k>, patched as it runs), of n: not started, a play button with
// the time as written; done, a check in its place. Running, as native's pill turned accent with the
// countdown in it: a selected chip with the stopwatch and no words, then the countdown the daemon keeps
// (progress{timer}, the only block that shows a live time, so the add-on sends nothing while it runs),
// held short by runningWeights so it is a stub of a bar and the time just after the chip.
func PillSlot(k, n int, p model.Pill) api.Block {
	id := numbered(PrefixTimer, k)
	var kids []api.Block
	switch {
	case p.Done:
		kids = []api.Block{api.Button(id, Label(p.Text), IconDone)}
	case !p.Started.IsZero() && p.Timer != "":
		chip := api.Chip(id, "", IconRunning)
		chip.Selected = true
		bar, rest := runningWeights(n)
		kids = []api.Block{chip, withWeight(api.Countdown(p.Timer), bar)}
		if rest > 0 {
			kids = append(kids, withWeight(api.Spacer(), rest))
		}
	default:
		kids = []api.Block{api.Button(id, Label(p.Text), IconPlay)}
	}
	r := api.Row(kids...)
	r.ID = numbered(PrefixPill, k)
	if len(kids) > 1 {
		r.Spacing = "small"
	}
	return r
}

// runningWeights are a running pill's countdown's and the spacer's after it, for a step of n timers.
// The host draws a timer's progress as a bar with its time ("00:00" wide, body words) at its end, and
// gives a row's weighted blocks what its chip and gaps leave, so the countdown is about 120 units of a
// landscape step pane's 570 (160 of 760 px on the Show 8: a bar of about 45 px, then the time) with one
// pill; with two the same in half the pane; with three it takes its whole third (a bar of about 18 px).
func runningWeights(n int) (bar, rest float64) {
	switch n {
	case 1:
		return 1, 3
	case 2:
		return 3, 2
	}
	return 1, 0
}

// Pills is the row of the step's timers, nil when it has none.
func Pills(c model.CookSnap) []api.Block {
	if len(c.Pills) == 0 {
		return nil
	}
	var kids []api.Block
	for k, p := range c.Pills {
		kids = append(kids, withWeight(PillSlot(k, len(c.Pills), p), 1))
	}
	r := api.Row(kids...)
	r.ID = IDPills
	return []api.Block{r}
}

// Foot weights, for a dot's tap room of native's cookDotW (56 units: 54 px on the Show 5, 72 on the Show 8).
//
// With centered labels (Features.CenterLabels) Back and Next are native's cookNavW (160), navWeight, and a
// dot navDotWeight, 160 to 56: in the 572 units of a landscape step's right pane (less 8-unit gaps) the
// four dots and the two pills come out at native's widths, and the host centres the pills' labels in
// them. They are that small because a weight is at most 12 (the dots' room upright, seven dots, is 9.8).
//
// Without, Back and Next are at their own width (the host draws a chip's label from its start, so only
// one at its own width has it centred), and the room between them is footWeight, the dots dotWeight each
// of it and the two spacers either side the rest, evenly.
const (
	navWeight, navDotWeight = 4, 1.4
	footWeight, dotWeight   = 20, 3.5
)

// Dots are the page dots of the foot, one for each page, the overview included, the one on screen lit,
// as the device takes them (f), in room, the weight the foot gives them, each chip dot each of it.
//
// With the host's dots block (Features.Dots): one block, drawn as the device's own page dots are, each in
// native's tap room, showing as many as its room holds around the lit one. A tap on another sends change
// with its number (App.change), never a digit key. A recipe of one page has none (a dot says nothing),
// nor one of more pages than a dots block may have (api.MaxDots, which no recipe seen comes near), and a
// spacer keeps their room.
//
// Without: a window of l.Dots chips around the page on screen, the current one selected. Each has a small
// dot for an icon and no words (so the host centres its icon), dotWeight wide: a chip is the only block a
// tap on it jumps from, and a tap on one goes to its page. Icons only, never digits (the anti-PIN-pad
// rule).
func Dots(c model.CookSnap, l layout.L, f Features, room, each float64) []api.Block {
	pages := c.Steps + 1
	if f.Dots {
		if pages < api.MinDots || pages > api.MaxDots {
			return []api.Block{withWeight(api.Spacer(), room)}
		}
		return []api.Block{withWeight(api.Dots(IDDots, pages, min(max(c.Step, 0), pages-1)), room)}
	}
	n := min(l.Dots, pages)
	first := min(max(c.Step-n/2, 0), pages-n)
	var out []api.Block
	for i := first; i < first+n; i++ {
		d := api.Chip(numbered(PrefixDot, i), "", IconDotSmall)
		if i == c.Step {
			d.Icon, d.Selected = IconDot, true
		}
		out = append(out, withWeight(d, each))
	}
	// The rest of their room either side of them, evenly: with centered labels only what fewer dots than
	// the window leave, else always some, so they keep off Back and Next; a weight is at least 1.
	pad := (room - float64(len(out))*each) / 2
	if pad > 0 || !f.CenterLabels {
		pad = max(pad, 1)
	}
	if pad > 0 {
		out = append(append([]api.Block{withWeight(api.Spacer(), pad)}, out...), withWeight(api.Spacer(), pad))
	}
	return out
}

// Foot is the step page's foot, as native's: Back at the start, the dots centred between, Next (Finish
// on the last step) in the accent at the end. With centered labels Back and Next are at native's widths
// and the dots have l.Dots dots' room between them, so fewer dots leave theirs to either side and Back and
// Next keep their width; without, both are at their own width and the dots have the rest. Every weight is
// from 1 to 12, as the device takes them.
func Foot(c model.CookSnap, l layout.L, lang string, f Features) api.Block {
	back, next := Secondary(IDBack, text.T(lang, "meals_back")), Primary(IDNext, nextLabel(c, lang))
	room, each := float64(footWeight), float64(dotWeight)
	switch {
	case f.CenterLabels:
		back, next = withWeight(back, navWeight), withWeight(next, navWeight)
		each = navDotWeight
		room = math.Round(float64(l.Dots)*each*10) / 10 // 5.6, 9.8: no float dust in the scene
	case f.Dots:
		room = 1 // the foot's one weighted child: all the room between Back and Next, the dots centred in it
	}
	kids := append([]api.Block{back}, Dots(c, l, f, room, each)...)
	r := api.Row(append(kids, next)...)
	r.Spacing = "small"
	return r
}

// StepSize is the size of a step's words: native draws them in 29 units on a short screen (body, 28) and
// in 34 on a tall one and upright, where title (38) is the nearer of the API's sizes; never smaller than
// body, read from a distance.
func StepSize(l layout.L) string {
	if l.Class == layout.Short {
		return api.SizeBody
	}
	return api.SizeTitle
}

// StepPage is step N, laid out as native's: on a landscape screen the ingredients' column on the left
// (on a tall screen under the photo and an "Ingredients" label, as native's band), and on the right where
// the cook is, the step's words (scrolled by the daemon when longer than their room), the timers and the
// foot. Upright the photo, the name, the servings with the "Ingredients (n)" toggle, then the step or
// the ingredient sheet, and the foot.
func StepPage(s model.Snapshot, lang string, f Features) []api.Block {
	c := s.Cook
	l := s.Layout
	// Native's pane: where the cook is in one line at its top and the timers over the foot stay put; only
	// the step's words between them scroll (the daemon scrolls a page's column with more than its room).
	head := lines(Text(StepHeader(c, lang), api.SizeSmall), 1)
	words := []api.Block{head, withWeight(api.Column(StepWords(c.Text, StepSize(l))...), 1)}
	words = append(words, Pills(c)...)
	if !l.Landscape() {
		sheet := api.Chip(IDSheet, Label(text.T(lang, "meals_ingredients_n", countLines(c))), "")
		sheet.Selected = c.Sheet
		kids := []api.Block{Photo(c), recipeName(c, 1),
			api.Row(Servings(c, lang), withWeight(api.Spacer(), 1), sheet)}
		kids = append(kids, notScaled(c, lang)...)
		if c.Sheet {
			// The ingredients stand over the step, under where the cook is, as natively.
			kids = append(kids, head, withWeight(IngredientList(c, lang), 1))
		} else {
			kids = append(kids, words...)
		}
		return append(kids, Foot(c, l, lang, f))
	}
	var left []api.Block
	if l.Class == layout.Tall {
		left = append(left, Photo(c), bold(Text(text.T(lang, "meals_ingredients"), api.SizeSmall)))
	}
	left = append(left, Servings(c, lang))
	left = append(left, ingredients(c, lang))
	lc := api.Column(left...)
	lc.Spacing = "small" // the ingredients' room before the gaps'
	right := api.Column(append(words, Foot(c, l, lang, f))...)
	// Native's columns: 345 units of ingredients beside 573 of step, weights 3 and 5.
	return []api.Block{withWeight(api.Row(withWeight(lc, 3), withWeight(right, 5)), 1)}
}

// MaxStepTexts is how many text blocks a step's words may take, MaxStepTexts times api.MaxText
// characters: more than any recipe's step, and a small part of a scene's blocks and bytes.
const MaxStepTexts = 8

// StepWords is a step's words at size, in as many text blocks as they need, one under the other: a text
// holds at most api.MaxText characters, and a step that is several paragraphs (an imported recipe's) would
// lose its tail behind an ellipsis. Each block ends at a paragraph's end when one is in reach, else after
// a sentence, else at a space; past MaxStepTexts blocks the last is cut.
//
// The words are held to MaxStepBytes first, cut at a character with "…".
func StepWords(words, size string) []api.Block {
	rest := cutBytes(strings.TrimSpace(text.Clean(words, true)), MaxStepBytes)
	var out []api.Block
	for len(out) < MaxStepTexts-1 && utf8.RuneCountInString(rest) > api.MaxText {
		chunk, tail := splitWords(rest, api.MaxText)
		out = append(out, Text(chunk, size))
		rest = tail
	}
	return append(out, Text(rest, size))
}

// splitWords is s's first part of at most n characters and what follows it, both trimmed: up to the last
// paragraph break in reach, else the last line break, else the last sentence's end, else the last space,
// else n characters.
func splitWords(s string, n int) (string, string) {
	r := []rune(s)
	head := string(r[:n])
	cut := -1
	for _, sep := range []string{"\n\n", "\n", ". ", "! ", "? ", "; ", " "} {
		if i := strings.LastIndex(head, sep); i > 0 {
			cut = i + len(sep)
			break
		}
	}
	if cut < 0 {
		cut = len(head)
	}
	return strings.TrimSpace(head[:cut]), strings.TrimSpace(s[cut:])
}

func countLines(c model.CookSnap) int {
	n := 0
	for _, l := range c.Lines {
		if l.Text != "" {
			n++
		}
	}
	return n
}

func trimSpace(s string) string { return strings.TrimSpace(s) }

// cutBytes is s held to n bytes, cut after a whole character and ended in "…" when it was longer.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	const ell = "…"
	end := n - len(ell)
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return strings.TrimSpace(s[:end]) + ell
}
