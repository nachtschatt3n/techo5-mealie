package scene

import (
	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/text"
)

// Plan is the Plan view's body: on a landscape screen a row of three day cards from the window (Today
// first; a swipe moves it a card, "This week" one to the left of Today), upright an agenda. Its first
// row on a landscape screen is the view chips, with the offline line at its end when there is one.
func Plan(s model.Snapshot, lang string, chips []api.Block) []api.Block {
	p := s.Plan
	if st, ok := feedState(p.FeedSnap, lang); ok {
		return append(top(chips), st...)
	}
	var out []api.Block
	if off := Offline(p.FeedSnap, s, lang); len(chips) > 0 && len(off) > 0 {
		out = top(chips, withWeight(align(off[0], "end"), 1))
	} else {
		out = append(top(chips), off...)
	}
	if p.Empty {
		return append(out, State(IconCalendar, text.T(lang, "meals_nothing_week"), false, lang)...)
	}
	budget := &planBudget{}
	if !s.Layout.Landscape() {
		var secs []api.Section
		for _, c := range p.Cols {
			sec := api.Section{Heading: Heading(colHead(c, s, lang, true)), Items: []api.Block{}}
			if c.Today {
				sec.Color = "accent"
			}
			sec.Items = append(sec.Items, budget.rows(c.Entries, p.Thumbs, lang, true)...)
			if len(c.Entries) == 0 {
				sec.Items = append(sec.Items, lines(Text(text.T(lang, "meals_nothing_planned"), api.SizeSmall), 1))
			}
			secs = append(secs, sec)
		}
		return append(out, withWeight(list(secs...), 1))
	}
	w := min(max(p.Window, 0), len(p.Cols))
	end := min(w+s.Layout.PlanWindow, len(p.Cols))
	var cards []api.Block
	for i := w; i < end; i++ {
		cards = append(cards, withWeight(dayCard(p.Cols[i], s, p.Thumbs, lang, budget), 1))
	}
	return append(out, withWeight(api.Row(cards...), 1))
}

// colHead is a card's heading: "This week", "Today", "Tomorrow", else "Wed 25"; in the agenda the long
// date, "Today, November 23", "Wednesday, November 25".
func colHead(c model.PlanCol, s model.Snapshot, lang string, long bool) string {
	today := model.DayStart(s.Now)
	var name string
	switch {
	case c.Week:
		return text.T(lang, "meals_this_week")
	case c.Date.Equal(today):
		name = text.T(lang, "meals_today")
	case c.Date.Equal(today.AddDate(0, 0, 1)):
		name = text.T(lang, "meals_tomorrow")
	case long:
		name = text.Weekday(c.Date, lang)
	default:
		return sprintf("%s %d", text.ShortWeekday(c.Date, lang), c.Date.Day())
	}
	if long {
		name += ", " + text.MonthDay(c.Date, lang)
	}
	return name
}

// dayCard is one day's card: Today's marked with the accent, the others with the rules, the heading in
// bold, and the day's entries in a list that scrolls on its own.
func dayCard(c model.PlanCol, s model.Snapshot, thumbs map[string]string, lang string, budget *planBudget) api.Block {
	accent := "rules"
	if c.Today {
		accent = "accent"
	}
	kids := []api.Block{lines(bold(Text(colHead(c, s, lang, false), api.SizeBody)), 1)}
	if len(c.Entries) == 0 {
		kids = append(kids, lines(Text(text.T(lang, "meals_nothing_planned"), api.SizeSmall), 1))
	} else {
		sec := api.Section{Items: budget.rows(c.Entries, thumbs, lang, false)}
		kids = append(kids, list(sec))
	}
	card := api.Card(accent, kids...)
	card.Spacing = "small"
	return card
}

// MaxDayEntries is the most entries one day shows, and MaxPlanEntries the most a page does; the rest are
// a "+N more" line. MaxEntryText is the most characters of an entry's name and of its note (a row shows
// one or two lines of them). An entry is up to 8 blocks, so a page of them stays well under the host's
// api.MaxBlocks and api.MaxScene.
const (
	MaxDayEntries  = 12
	MaxPlanEntries = 40
	MaxEntryText   = 160
)

// planBudget is what a plan page has used of what the host takes: the thumbnails (api.MaxImages a page,
// each one drawn counted, so a recipe planned twice is two) and the entries. A thumbnail past the
// images' limit falls back to the row's icon.
type planBudget struct{ images, entries int }

// rows are a day's entry rows, held to the budget, a "+N more" line for the rest.
func (b *planBudget) rows(entries []model.PlanEntry, thumbs map[string]string, lang string, agenda bool) []api.Block {
	var out []api.Block
	for j, e := range entries {
		if j >= MaxDayEntries || b.entries >= MaxPlanEntries {
			return append(out, lines(Text(text.T(lang, "addon_more_n", len(entries)-j), api.SizeSmall), 1))
		}
		b.entries++
		t := thumbs
		if _, ok := thumbs[e.Thumb]; ok && e.Thumb != "" {
			if b.images >= api.MaxImages {
				t = nil
			} else {
				b.images++
			}
		}
		out = append(out, EntryRow(e, t, lang, agenda))
	}
	return out
}

// EntryRow is one entry, as native's row (mealsPlanRow): its recipe's picture at the start, the meal type
// and the time over the name (two lines; one in the agenda, where a note is joined as "Name – text"; a
// note's own words one line under its name), and a "›" at the end of an entry that opens a recipe. A
// cookable entry is tappable (plan_<key>, named by its Key) and opens the recipe at the plan's scale.
//
// The picture, once put, is an image block of its own at the row's start rather than the row's
// thumbnail: the daemon draws a thumbnail a button tall (60 units), an image at its own pixels at the
// screen's scale (images.ThumbSize, 72, native's mealsPlanThumb). Until then, and for a note, the row's
// leading icon.
func EntryRow(e model.PlanEntry, thumbs map[string]string, lang string, agenda bool) api.Block {
	var top []api.Block
	if t := text.MealType(e.Type, lang); t != "" {
		top = append(top, lines(bold(Text(t, api.SizeSmall)), 1))
	}
	if e.Recipe != nil {
		if d := text.Duration(e.Recipe.TotalTimeSeconds, lang); d != "" {
			top = append(top, withWeight(lines(align(Text(d, api.SizeSmall), "end"), 1), 1))
		}
	}
	var col []api.Block
	if len(top) > 0 {
		col = append(col, api.Row(top...))
	}
	name := cut(e.Name(), MaxEntryText)
	note := ""
	if !e.Cookable() {
		note = cut(trimSpace(e.Text), MaxEntryText)
	}
	switch {
	case agenda && note != "":
		col = append(col, lines(Text(name+" – "+note, api.SizeBody), 1))
	case agenda:
		col = append(col, lines(Text(name, api.SizeBody), 1))
	case note != "":
		col = append(col, lines(Text(name, api.SizeBody), 1), lines(Text(note, api.SizeSmall), 1))
	default:
		col = append(col, lines(Text(name, api.SizeBody), 2))
	}
	c := api.Column(col...)
	c.Spacing = "none"
	kids := []api.Block{withWeight(c, 1)}
	if e.Cookable() {
		kids = append(kids, Text("›", api.SizeBody))
	}
	r := api.Row(kids...)
	if e.Cookable() && e.Key != "" {
		r.ID = PlanID(e.Key)
	}
	switch name, ok := thumbs[e.Thumb]; {
	case ok && e.Thumb != "":
		r.Children = append([]api.Block{api.ImageNamed(name)}, r.Children...)
	case e.Cookable() || e.Recipe != nil:
		r.Icon = IconRecipe
	default:
		r.Icon = IconNote
	}
	return r
}
