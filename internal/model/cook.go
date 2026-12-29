package model

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
)

// The cooking model, ported from meals_cook.go without its locks (everything here runs on the app's
// one loop) and with the device's timer started by the app through the daemon.

const (
	MaxScale = 4  // cookMaxScale
	Pills    = 3  // cookPills
	NameMost = 24 // cookNameMost
)

// Pill is one timer a step offers.
type Pill struct {
	// Text is the time as the step wrote it ("10-15 Min."), or the step's duration as a clock.
	Text string
	D    time.Duration
	// Started is when it was started; zero while it has not been. Timer is the daemon's id for it.
	Started time.Time
	Timer   string
	// Done is a timer that rang or was stopped or canceled.
	Done bool
}

// Line is one line of the ingredients.
type Line struct {
	Section string
	Text    string
	Scaled  bool
	Used    bool
}

type pillState struct {
	started time.Time
	timer   string
	done    bool
}

// Cook is one recipe being cooked.
type Cook struct {
	Recipe  mealie.Recipe
	step    int
	scale   float64
	pills   map[[2]int]*pillState
	touched time.Time
	sheet   bool
}

func newCook(r mealie.Recipe, scale float64, now time.Time) *Cook {
	c := &Cook{Recipe: r, pills: map[[2]int]*pillState{}, touched: now}
	c.scale = c.clamp(scale)
	return c
}

func (c *Cook) clamp(s float64) float64 {
	if s <= 0 || math.IsNaN(s) || math.IsInf(s, 0) {
		s = 1
	}
	return min(max(s, c.floor()), MaxScale)
}

func (c *Cook) floor() float64 {
	if b := c.Recipe.Base(); b > 0 {
		return min(1/b, 1)
	}
	return 0.5
}

// Steps is the number of steps; Step the page (0 the overview).
func (c *Cook) Steps() int { return len(c.Recipe.Steps) }
func (c *Cook) Step() int  { return c.step }

// Go moves to page n, cut to the overview and the last step, never wrapped. A page turn shuts the
// portrait ingredient sheet (cookUIState.page).
func (c *Cook) Go(n int) bool {
	n = min(max(n, 0), len(c.Recipe.Steps))
	if n == c.step {
		return false
	}
	c.step = n
	c.sheet = false
	return true
}

func (c *Cook) Next() bool { return c.Go(c.step + 1) }
func (c *Cook) Back() bool { return c.Go(c.step - 1) }

// Last is whether the page is the last, where Next finishes.
func (c *Cook) Last() bool { return c.step >= len(c.Recipe.Steps) }

func (c *Cook) current() (mealie.Step, bool) {
	if c.step < 1 || c.step > len(c.Recipe.Steps) {
		return mealie.Step{}, false
	}
	return c.Recipe.Steps[c.step-1], true
}

// Text is the step's words (Body), "" on the overview.
func (c *Cook) Text() string {
	if s, ok := c.current(); ok {
		return s.Body()
	}
	return ""
}

// Summary is the step's short heading, else its section title as plain words (Section's
// mealie.Plain); "" on the overview.
func (c *Cook) Summary() string {
	if s, ok := c.current(); ok {
		if t := strings.TrimSpace(s.Summary); t != "" {
			return t
		}
		return strings.TrimSpace(mealie.Plain(s.Title))
	}
	return ""
}

// Scale is the multiple of the recipe's amounts.
func (c *Cook) Scale() float64 { return c.scale }

// Servings is the servings at the scale, false for a recipe that does not say how many it makes.
func (c *Cook) Servings() (float64, bool) {
	b := c.Recipe.Base()
	return b * c.scale, b > 0
}

// More and Less move the scale a step: a whole serving from the one it is at when the recipe says how
// many it makes, else half a recipe.
func (c *Cook) More() bool { return c.rescale(1) }
func (c *Cook) Less() bool { return c.rescale(-1) }

func (c *Cook) rescale(dir float64) bool {
	var next float64
	if b := c.Recipe.Base(); b > 0 {
		next = c.clamp(max((math.Round(b*c.scale)+dir*c.servingStep())/b, c.floor()))
	} else {
		next = c.clamp(max(c.scale+dir/2, c.floor()))
	}
	if next == c.scale {
		return false
	}
	c.scale = next
	return true
}

// Bounds is the stepper's: its value, least and most, and step. With a base it counts servings (the
// value is the servings at the scale), without it the scale itself in halves.
func (c *Cook) Bounds() (value, lo, hi, step float64) {
	if b := c.Recipe.Base(); b > 0 {
		return round2(b * c.scale), round2(b * c.floor()), round2(b * MaxScale), c.servingStep()
	}
	return round2(c.scale), 0.5, MaxScale, 0.5
}

// MaxStepperSteps is the most steps a stepper's range may hold (addonapi.MaxStepperSteps).
const MaxStepperSteps = 1000

// servingStep is how many servings − and + move: one, as natively, unless the range from one serving to
// four times the base would be more than a stepper may hold (a base over 250, "500 g" of jam), when it
// is the fewest whole servings that keep it within.
func (c *Cook) servingStep() float64 {
	b := c.Recipe.Base()
	if b <= 0 {
		return 1
	}
	span := round2(b*MaxScale) - round2(b*c.floor())
	return max(1, math.Ceil(span/MaxStepperSteps-1e-9))
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

// Lines are the ingredients at the scale, the ones the step uses marked.
func (c *Cook) Lines() []Line {
	used := map[int]bool{}
	if s, ok := c.current(); ok {
		for _, i := range c.Recipe.Uses(s) {
			used[i] = true
		}
	}
	out := make([]Line, len(c.Recipe.Ingredients))
	for i, ing := range c.Recipe.Ingredients {
		text, scaled := mealie.Amount(ing, c.scale)
		out[i] = Line{Section: strings.TrimSpace(ing.Title), Text: text, Scaled: scaled, Used: used[i]}
	}
	return out
}

// NotScaled is whether "Some amounts aren't scaled" shows.
func (c *Cook) NotScaled() bool {
	if c.scale == 1 {
		return false
	}
	for _, ing := range c.Recipe.Ingredients {
		if text, scaled := mealie.Amount(ing, c.scale); text != "" && !scaled {
			return true
		}
	}
	return false
}

// Pills are the step's timers: its duration when it has one the daemon takes (at most
// mealie.MaxDuration, a day), else up to three times in its text.
func (c *Cook) Pills() []Pill {
	s, ok := c.current()
	if !ok {
		return nil
	}
	var out []Pill
	// In seconds, so a duration of years does not overflow on the way to the comparison.
	if s.DurationSeconds > 0 && int64(s.DurationSeconds) <= int64(mealie.MaxDuration/time.Second) {
		d := time.Duration(s.DurationSeconds) * time.Second
		out = []Pill{{Text: Clock(d), D: d}}
	} else {
		for _, f := range mealie.Durations(mealie.Plain(s.Text)) {
			out = append(out, Pill{Text: f.Text, D: f.D})
		}
	}
	if len(out) > Pills {
		out = out[:Pills]
	}
	for i := range out {
		if p := c.pills[[2]int{c.step, i}]; p != nil {
			out[i].Started, out[i].Timer, out[i].Done = p.started, p.timer, p.done
		}
	}
	return out
}

// TimerName is what a step's timer is called (cookTimerName): its summary when that is at most 24
// characters, else "<Recipe> N", cut to 24.
func TimerName(s mealie.Step, recipe string, n int) string {
	name := strings.TrimSpace(s.Summary)
	if name == "" || len([]rune(name)) > NameMost {
		name = fmt.Sprintf("%s %d", strings.TrimSpace(recipe), n)
		if strings.TrimSpace(recipe) == "" {
			name = fmt.Sprintf("%d", n)
		}
	}
	if r := []rune(name); len(r) > NameMost {
		name = strings.TrimSpace(string(r[:NameMost]))
	}
	return name
}

// Clock is a duration as "10:00" or "1:30:00" (cookClock).
func Clock(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// TimerStart is a timer the app is to start on the device for pill Pill of step Step.
type TimerStart struct {
	Step, Pill int
	Name       string
	D          time.Duration
}

type cookState struct {
	slug  string
	scale float64
	feed  Feed
	c     *Cook
	gone  bool
	photo string // the name of the photo put, "" while there is none
	// at is when the recipe was opened or the Cooking view last in view or touched (meals.recipe.at):
	// the Cooking chip goes Keep after it, even with the page up on another view (cookShown).
	at time.Time
}

// cookAlive is whether a recipe is open and its chip shows (cookShown).
func (m *Model) cookAlive() bool {
	return m.cook.slug != "" && m.now().Sub(m.cook.at) <= Keep
}

// cookSeen is the Cooking view drawn: on the page in view, its chip's half hour starts again.
func (m *Model) cookSeen() {
	if m.shown && m.view == Cooking && m.cookAlive() {
		m.cook.at = m.now()
	}
}

// sameRecipe is whether r is the recipe the cook has, by id when either has one, else by slug
// (mealsCook.sameRecipe).
func sameRecipe(a, r mealie.Recipe) bool {
	if a.ID != "" || r.ID != "" {
		return a.ID == r.ID
	}
	return a.Slug == r.Slug
}

// Open is the recipe being cooked, nil while none is loaded.
func (m *Model) Open() *Cook { return m.cook.c }

// Slug is the recipe open, "" for none.
func (m *Model) Slug() string { return m.cook.slug }

// Gone is whether Mealie said the open recipe is not there (404).
func (m *Model) Gone() bool { return m.cook.gone }

// OpenRecipe puts the Cooking view up at a recipe (openRecipe): the state kept when it is the same
// recipe touched within Keep, else a new one on the overview at scale, once it is read.
func (m *Model) OpenRecipe(slug string, scale float64) {
	now := m.now()
	slug = strings.TrimSpace(slug)
	k := &m.cook
	m.leaveForCooking()
	// The same recipe by the name it was opened with, or by the other one (an id from Home Assistant,
	// the slug from a tap in the plan): native compares the recipe it reads by id.
	same := k.slug == slug || (k.c != nil && (k.c.Recipe.ID == slug || k.c.Recipe.Slug == slug))
	if same && !k.gone && (k.c == nil || now.Sub(k.c.touched) <= Keep) {
		k.at = now
		m.view = Cooking
		m.Touched()
		return
	}
	*k = cookState{slug: slug, scale: scale, at: now}
	m.view = Cooking
	m.Touched()
}

// OpenLoaded opens a recipe already read (by a command, within its deadline), so it needs no fetch.
func (m *Model) OpenLoaded(r mealie.Recipe, slug string, scale float64) {
	m.OpenRecipe(slug, scale)
	if m.cook.c == nil && !m.cook.feed.Busy {
		m.RecipeDone(Fetch{Kind: FetchRecipe, Gen: m.gen, Slug: m.cook.slug}, r, nil)
	}
}

// RecipeDone takes a recipe fetch's result. A recipe opened since is not replaced by it.
func (m *Model) RecipeDone(f Fetch, r mealie.Recipe, err error) {
	if f.Gen != m.gen || f.Slug != m.cook.slug {
		return
	}
	now := m.now()
	k := &m.cook
	if errors.Is(err, mealie.ErrNotFound) {
		k.feed.done(now, nil, 0)
		k.gone = true
		return
	}
	k.feed.done(now, err, 0)
	if err != nil {
		return
	}
	if k.c != nil && sameRecipe(k.c.Recipe, r) {
		// A second read of the recipe being cooked (it was opened again while the first was on its
		// way): the step, the ticks and the timers stay (mealsCookOpen).
		return
	}
	k.c = newCook(r, k.scale, now)
}

// RecipeFeed is the recipe's fetch state.
func (m *Model) RecipeFeed() Feed { return m.cook.feed }

// Finish closes the recipe and switches to Plan; the Cooking chip goes.
func (m *Model) Finish() {
	m.cook = cookState{photo: m.cook.photo}
	m.view = m.CookFrom()
	m.plan.feed.refetch()
	m.Touched()
}

// Remembered is the recipe open within Keep of the page last being seen (for show cooking).
func (m *Model) Remembered() (string, bool) {
	if !m.cookAlive() {
		return "", false
	}
	return m.cook.slug, true
}

// Cooking is the recipe being cooked when the Cooking view is on the page in view (meals_step's rule).
func (m *Model) Cooking() *Cook {
	if !m.shown || m.view != Cooking {
		return nil
	}
	return m.cook.c
}

// ToggleSheet opens or shuts the portrait ingredient sheet.
func (m *Model) ToggleSheet() {
	if c := m.cook.c; c != nil {
		c.sheet = !c.sheet
		m.Touched()
	}
}

// StepTimer is the timer to start for the step's pill i, false when there is none or it has been.
func (m *Model) StepTimer(i int) (TimerStart, bool) {
	c := m.cook.c
	if c == nil {
		return TimerStart{}, false
	}
	pills := c.Pills()
	if i < 0 || i >= len(pills) || !pills[i].Started.IsZero() {
		return TimerStart{}, false
	}
	s, _ := c.current()
	return TimerStart{Step: c.step, Pill: i, Name: TimerName(s, c.Recipe.Name, c.step), D: pills[i].D}, true
}

// TimerStarted records a timer the daemon started for a pill.
func (m *Model) TimerStarted(t TimerStart, id string) {
	if c := m.cook.c; c != nil && id != "" {
		c.pills[[2]int{t.Step, t.Pill}] = &pillState{started: m.now(), timer: id}
		m.Touched()
	}
}

// TimerEnded marks the pill of a timer that rang, was stopped or canceled. It reports whether one was.
func (m *Model) TimerEnded(id string) bool {
	if c := m.cook.c; c != nil {
		for _, p := range c.pills {
			if p.timer == id && !p.done {
				p.done = true
				return true
			}
		}
	}
	return false
}

// KeepTimers marks done every started pill whose timer is not among alive.
func (m *Model) KeepTimers(alive map[string]bool) {
	if c := m.cook.c; c != nil {
		for _, p := range c.pills {
			if !p.done && !alive[p.timer] {
				p.done = true
			}
		}
	}
}

// WantAwake is whether the screen is to be held awake: the page in view on Cooking with a recipe
// open, the keep-awake setting on, and a touch or a step command within AwakeMost.
func (m *Model) WantAwake() bool {
	c := m.cook.c
	return m.shown && m.view == Cooking && c != nil && m.cfg.KeepAwake && m.now().Sub(c.touched) < AwakeMost
}

// PhotoWanted is the address of the open recipe's photo to put, at the size the layout draws it, or ""
// while none is wanted: the page is not in view on Cooking (native lets it go 10 s after its last frame). A box wider than 640 px gets the original, else min-original.
func (m *Model) PhotoWanted() (url, fallback string) {
	c := m.cook.c
	if c == nil || !m.shown || m.view != Cooking {
		return "", ""
	}
	cl := m.cfg.Client()
	minURL := cl.ImageURL(c.Recipe.ID, c.Recipe.Image, mealie.Min)
	if m.Layout.PhotoW > 640 {
		return cl.ImageURL(c.Recipe.ID, c.Recipe.Image, mealie.Original), minURL
	}
	return minURL, ""
}

// SetPhoto records the photo put under name ("" when it was let go).
func (m *Model) SetPhoto(name string) { m.cook.photo = name }

// Photo is the name of the photo put, "" for none.
func (m *Model) Photo() string { return m.cook.photo }
