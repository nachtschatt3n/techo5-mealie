package model

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
)

// PlanEntry is one entry of the plan, with the address of its recipe's thumbnail ("" for none) and the
// key its row is named by (plan_<key>).
type PlanEntry struct {
	mealie.Entry
	Thumb string
	Key   string
}

// planKeys gives each entry the key its row is named by: its Mealie id, which stays the entry's whatever
// a fetch puts before it, so a tap names the entry that was drawn. An entry with no id, or one whose id
// came already, is "k" and 12 hex digits of a hash of what it is and how many such came before it.
type planKeys map[string]bool

func (k planKeys) key(e mealie.Entry) string {
	if e.ID > 0 {
		if s := strconv.Itoa(e.ID); !k[s] {
			k[s] = true
			return s
		}
	}
	slug := ""
	if e.Recipe != nil {
		slug = e.Recipe.Slug
	}
	for n := 0; ; n++ {
		h := fnv.New64a()
		_, _ = fmt.Fprintf(h, "%d\x00%s\x00%s\x00%s\x00%s\x00%d", e.ID, e.Date, e.Type, slug, e.Title, n)
		if s := fmt.Sprintf("k%012x", h.Sum64()&0xffffffffffff); !k[s] {
			k[s] = true
			return s
		}
	}
}

// PlanData is the plan of seven days from From, and the entries for the whole week.
type PlanData struct {
	From time.Time
	Week []PlanEntry
	Days [PlanDays][]PlanEntry
}

// BuildPlan deals the entries out to their days (meals_plan.go mealsPlanBuild): sorted by meal type,
// those with no name dropped, the week's apart, dates outside the seven days dropped.
func BuildPlan(c mealie.Client, from time.Time, entries []mealie.Entry) PlanData {
	d := PlanData{From: DayStart(from)}
	entries = slices.Clone(entries)
	mealie.SortDay(entries)
	keys := planKeys{}
	for _, e := range entries {
		if e.Name() == "" {
			continue
		}
		pe := PlanEntry{Entry: e, Key: keys.key(e)}
		if e.Recipe != nil {
			pe.Thumb = c.ImageURL(e.Recipe.ID, e.Recipe.Image, mealie.Tiny)
		}
		if e.Week() {
			d.Week = append(d.Week, pe)
			continue
		}
		for i := range PlanDays {
			if d.From.AddDate(0, 0, i).Format("2006-01-02") == e.Date {
				d.Days[i] = append(d.Days[i], pe)
				break
			}
		}
	}
	return d
}

// PlanCol is one card of the strip (one heading of the agenda): the week's, or a day's.
type PlanCol struct {
	Week    bool
	Date    time.Time
	Today   bool
	Entries []PlanEntry
}

// Cols are the cards to show on the day of today: the week's first, if it has anything, then the days
// from today (a plan fetched before midnight still has yesterday in it, which is not shown).
func (d PlanData) Cols(today time.Time) []PlanCol {
	var out []PlanCol
	if len(d.Week) > 0 {
		out = append(out, PlanCol{Week: true, Entries: d.Week})
	}
	t0 := DayStart(today)
	for i := range PlanDays {
		date := d.From.AddDate(0, 0, i)
		if date.Before(t0) {
			continue
		}
		out = append(out, PlanCol{Date: date, Today: date.Equal(t0), Entries: d.Days[i]})
	}
	return out
}

// Empty is whether nothing at all is planned.
func (d PlanData) Empty() bool {
	if len(d.Week) > 0 {
		return false
	}
	for _, day := range d.Days {
		if len(day) > 0 {
			return false
		}
	}
	return true
}

type planState struct {
	feed   Feed
	data   PlanData
	day    string // the day the plan was fetched on
	rolled string // the day the plan was last fetched again for, after the date changed under it
	window int    // the first card the landscape strip shows
	key    string // what the window was anchored for: today and whether the week card is there
}

// anchor puts the strip's window on Today's card when the day changes or the week card comes or goes.
func (p *planState) anchor(m *Model, now time.Time) {
	if !p.feed.Loaded {
		return
	}
	hasWeek := len(p.data.Week) > 0
	key := dayKey(now)
	if hasWeek {
		key += "+week"
	}
	if key == p.key {
		return
	}
	p.key = key
	p.window = 0
	if hasWeek {
		p.window = 1
	}
	p.clamp(m)
}

func (p *planState) clamp(m *Model) {
	n := len(p.data.Cols(m.now()))
	most := max(n-m.Layout.PlanWindow, 0)
	p.window = min(max(p.window, 0), most)
}

// PlanDone takes a plan fetch's result.
func (m *Model) PlanDone(f Fetch, entries []mealie.Entry, err error) {
	if f.Gen != m.gen {
		return
	}
	now := m.now()
	m.plan.feed.done(now, err, PlanEvery)
	if err != nil {
		return
	}
	// The days asked for, in the zone the model is in now: a fetch started before a time zone change
	// lands after it.
	m.plan.data = BuildPlan(f.Client, sameDayIn(f.From, m.Loc), entries)
	m.plan.day = dayKey(f.From)
	m.plan.anchor(m, now)
	m.plan.clamp(m)
}

// PlanCols is the plan's cards today.
func (m *Model) PlanCols() []PlanCol { return m.plan.data.Cols(m.now()) }

// PlanWindow is the first card the strip shows.
func (m *Model) PlanWindow() int { return m.plan.window }

// SlidePlan moves the strip by one card: left shows later days, right earlier ones (the week card).
func (m *Model) SlidePlan(by int) bool {
	was := m.plan.window
	m.plan.window += by
	m.plan.clamp(m)
	m.Touched()
	return m.plan.window != was
}

// PlanEntries is the plan's entries in the page's order: the cards in order, the entries of each in
// order.
func (m *Model) PlanEntries() []PlanEntry {
	var out []PlanEntry
	for _, c := range m.PlanCols() {
		out = append(out, c.Entries...)
	}
	return out
}

// PlanEntryByKey is the entry the page shows whose Key is key, and whether there is one.
func (m *Model) PlanEntryByKey(key string) (PlanEntry, bool) {
	for _, e := range m.PlanEntries() {
		if key != "" && e.Key == key {
			return e, true
		}
	}
	return PlanEntry{}, false
}

// Tonight is the recipe to cook today: the dinner that has one, else the first cookable entry in
// meal-type order (meals_actions.go mealsToday). ok is false when nothing today can be cooked.
func Tonight(entries []mealie.Entry) (mealie.Entry, bool) {
	entries = slices.Clone(entries)
	mealie.SortDay(entries)
	var pick *mealie.Entry
	for i, e := range entries {
		if !e.Cookable() {
			continue
		}
		if pick == nil {
			pick = &entries[i]
		}
		if e.Type == "dinner" {
			pick = &entries[i]
			break
		}
	}
	if pick == nil {
		return mealie.Entry{}, false
	}
	return *pick, true
}

// TonightFromPlan is Tonight of the plan fetched, for the card over the clock.
func (m *Model) TonightFromPlan() (mealie.Entry, bool) {
	if !m.plan.feed.Loaded {
		return mealie.Entry{}, false
	}
	today := DayStart(m.now())
	for i := range PlanDays {
		if m.plan.data.From.AddDate(0, 0, i).Equal(today) {
			var es []mealie.Entry
			for _, e := range m.plan.data.Days[i] {
				es = append(es, e.Entry)
			}
			return Tonight(es)
		}
	}
	return mealie.Entry{}, false
}

// ThumbsWanted is the thumbnails the plan page would draw, in its order, at most ThumbsHeld: the
// strip's window on a landscape screen, the agenda's top upright.
func (m *Model) ThumbsWanted() []PlanEntry {
	cols := m.PlanCols()
	if m.Layout.Landscape() {
		w := m.plan.window
		cols = cols[min(w, len(cols)):min(w+m.Layout.PlanWindow, len(cols))]
	}
	var out []PlanEntry
	seen := map[string]bool{}
	for _, c := range cols {
		for _, e := range c.Entries {
			if e.Thumb == "" || seen[e.Thumb] {
				continue
			}
			seen[e.Thumb] = true
			out = append(out, e)
			if len(out) == ThumbsHeld {
				return out
			}
		}
	}
	return out
}
