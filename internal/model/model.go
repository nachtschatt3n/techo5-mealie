// Package model is the Meals add-on's state, with no I/O and no clock of its own: what the page shows,
// what is due to be fetched, what a tap or a command changes. The app package does the fetching, the
// writing and the talking to the daemon, and hands the results back here; the scene package draws a
// Snapshot of it. Everything runs on the app's one event loop, so nothing here locks.
//
// The rules are the native Meals page's (techo5 meals-up-7-blueprint-v4, echod/internal/feature/display
// meals*.go), each named where it is copied.
package model

import (
	"errors"
	"strings"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/layout"
	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
)

// View is one of the page's four views.
type View string

const (
	Shopping View = "shopping"
	Plan     View = "plan"
	Recipes  View = "recipes"
	Cooking  View = "cooking"
)

// The native page's timings (meals.go, meals_cook.go, meals_shopping.go, meals_plan.go).
const (
	ShopEvery  = 30 * time.Second
	PlanEvery  = 5 * time.Minute
	Keep       = 30 * time.Minute // mealsKeep: the view and recipe are remembered this long
	Away       = 15 * time.Second // mealsAway: a reopening after this long refetches at once
	Bounce     = 250 * time.Millisecond
	UndoFor    = 5 * time.Second
	NoteFor    = 5 * time.Second
	AwakeMost  = 3 * time.Hour // cookAwakeMost
	AwakeHold  = 30 * time.Minute
	AwakeRenew = 25 * time.Minute
	PhotoKeep  = 10 * time.Second // the photo is let go this long after the page left Cooking
	PlanDays   = 7
	ThumbsHeld = 6
	ShopCap    = 150 // items on one page of a long list, to stay inside 500 blocks and 64 KB
)

// Backoff is how long to wait after n failures in a row (mealsBackoff): 30 s, 1 min, 2 min, then 5 min.
func Backoff(n int) time.Duration {
	switch {
	case n <= 1:
		return 30 * time.Second
	case n == 2:
		return time.Minute
	case n == 3:
		return 2 * time.Minute
	}
	return 5 * time.Minute
}

// Config is the add-on's settings, as the app read them.
type Config struct {
	URL, Token string
	// List is the shopping list to show, by name or id; "" is the first.
	List      string
	KeepAwake bool
	Card      bool
	// CardFrom and CardUntil are the hours of the day, local time, between which the card is up
	// (CardShownAt): from CardFrom:00 to CardUntil:00. The settings card_from and card_until, by default
	// DefaultCardFrom and DefaultCardUntil.
	CardFrom, CardUntil int
	// BadAddress is set when an address was given that ParseURL refused.
	BadAddress bool
}

// The hours the card is up when the settings leave them out: the afternoon and the evening, when the
// question is what is for dinner, and not the morning, when the clock is read for the time.
const (
	DefaultCardFrom  = 12
	DefaultCardUntil = 22
)

// CardShownAt is whether the card is up at t, read in t's zone: from CardFrom:00 up to CardUntil:00. A
// CardFrom after CardUntil runs over midnight (20 to 2 is the evening and the night); the same hour in
// both, or 0 to 24, is the whole day.
func (c Config) CardShownAt(t time.Time) bool {
	from, until, h := c.CardFrom, c.CardUntil, t.Hour()
	switch {
	case from == until || (from == 0 && until == 24):
		return true
	case from < until:
		return h >= from && h < until
	}
	return h >= from || h < until
}

// Set is whether Mealie is set up: an address and a token.
func (c Config) Set() bool { return c.URL != "" && c.Token != "" && !c.BadAddress }

// Key names the server and the choices the data is fetched for (mealsServer): when it changes, nothing
// fetched before is the new settings'.
func (c Config) Key() string { return c.URL + "\x00" + c.Token + "\x00" + c.List }

// Client is the Mealie client for the settings.
func (c Config) Client() mealie.Client { return mealie.Client{URL: c.URL, Token: c.Token} }

// Problem is what a failure looks like on the page.
type Problem int

const (
	NoProblem Problem = iota
	Unreachable
	TokenRefused
	UseHTTPS
)

// ProblemOf sorts an error the way the page tells failures apart (mealsProblem).
func ProblemOf(err error) Problem {
	switch {
	case err == nil:
		return NoProblem
	case errors.Is(err, mealie.ErrToken):
		return TokenRefused
	case errors.Is(err, mealie.ErrUseHTTPS):
		return UseHTTPS
	}
	return Unreachable
}

// Feed is one thing fetched on a schedule: whether it has data, when it last did, why the last fetch
// failed, and when the next is due.
type Feed struct {
	Loaded  bool
	Fetched time.Time
	Err     error
	Fails   int
	Next    time.Time
	Busy    bool
	// again is a fetch asked for while one was on its way (a write went through, another list was
	// picked): the one on its way read too early, so another goes as soon as it lands (native: the
	// forced reload drops the fetch in flight).
	again bool
}

func (f *Feed) due(now time.Time) bool { return !f.Busy && !now.Before(f.Next) }

// refetch has the feed read again at once, or as soon as the fetch on its way lands.
func (f *Feed) refetch() {
	f.Next = time.Time{}
	if f.Busy {
		f.again = true
	}
}

func (f *Feed) done(now time.Time, err error, every time.Duration) {
	f.Busy = false
	if err != nil {
		f.Err = err
		f.Fails++
		f.Next = now.Add(Backoff(f.Fails))
	} else {
		f.Loaded, f.Fetched, f.Err, f.Fails = true, now, nil, 0
		f.Next = now.Add(every)
	}
	if f.again {
		f.again = false
		f.Next = time.Time{}
	}
}

// FetchKind is what a Fetch reads.
type FetchKind int

const (
	FetchShopping FetchKind = iota
	FetchPlan
	FetchRecipe
	FetchRecipes
)

// Fetch is one read the app is to make: of the kind, for the settings of generation Gen, started at
// Started. Its result comes back with it.
type Fetch struct {
	Kind    FetchKind
	Gen     int
	Started time.Time
	Client  mealie.Client
	// Pick is the shopping list's choice as it stood when the fetch started.
	Pick ListPick
	// From and To are the plan's days.
	From, To time.Time
	// Slug is the recipe's.
	Slug string
}

// Model is the page's state.
type Model struct {
	// Now is the clock; Loc the device's time zone.
	Now func() time.Time
	Loc *time.Location
	// Layout is the screen's, from hello.
	Layout layout.L
	// Hour12 is whether times of day are said on a 12-hour clock (text.Hour12: the clock setting).
	Hour12 bool

	cfg Config
	gen int

	view     View
	shown    bool
	hiddenAt time.Time
	seenAt   time.Time // the last time the page was in view or touched
	bounce   map[string]time.Time

	shop    shopState
	plan    planState
	recipes recipesState
	cook    cookState
	// from is the view the open recipe was opened from, Plan or Recipes: where Finish and the back
	// gesture go. "" is Plan.
	from View

	thumbMap map[string]string // thumbnails put, by address: kept across settings changes, as the images are
}

// New is a model on the Shopping view, nothing fetched, at the clock and in the zone given.
func New(now func() time.Time, loc *time.Location, l layout.L) *Model {
	if loc == nil {
		loc = time.Local
	}
	m := &Model{Now: now, Loc: loc, Layout: l, view: Shopping, bounce: map[string]time.Time{}}
	m.shop.reset()
	return m
}

func (m *Model) now() time.Time { return m.Now().In(m.Loc) }

// SetLoc puts the model in another time zone (the time_zone setting). The plan fetched is kept for the
// days it was fetched for, now midnights of the new zone, so today's card and tonight's meal are found
// at once, and it is fetched again for the new zone's today.
func (m *Model) SetLoc(loc *time.Location) {
	if loc == nil {
		return
	}
	m.Loc = loc
	if m.plan.feed.Loaded {
		m.plan.data.From = sameDayIn(m.plan.data.From, loc)
		m.plan.key = ""
		m.plan.anchor(m, m.now())
	}
	m.plan.feed.refetch()
}

// sameDayIn is midnight in loc of t's calendar day, read in t's own zone.
func sameDayIn(t time.Time, loc *time.Location) time.Time {
	y, mo, d := t.Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, loc)
}

// Config is the settings in force.
func (m *Model) Config() Config { return m.cfg }

// Gen is the settings' generation: a result fetched for another is dropped.
func (m *Model) Gen() int { return m.gen }

// SetConfig takes new settings. When the server, the token or the list changed, everything fetched and
// the open recipe are dropped (mealsServer), and it reports true.
func (m *Model) SetConfig(c Config) bool {
	old := m.cfg
	m.cfg = c
	if old.Key() == c.Key() && old.BadAddress == c.BadAddress {
		return false
	}
	m.gen++
	m.shop.reset()
	m.plan = planState{}
	m.recipes = recipesState{}
	m.cook = cookState{}
	if m.view == Cooking {
		m.view = Shopping
	}
	return true
}

// View is the view on the page.
func (m *Model) View() View { return m.view }

// Shown is whether the page is in view.
func (m *Model) Shown() bool { return m.shown }

// SetView switches the view, as a tap on the switcher does. Cooking only while its chip shows. The view
// switched to is fetched when its feed is due, as the native page does: a switch does not force a read.
func (m *Model) SetView(v View) bool {
	if v == Cooking && !m.cookAlive() {
		return false
	}
	if v == m.view {
		return false
	}
	if v == Cooking {
		m.leaveForCooking()
	}
	m.view = v
	m.Touched()
	return true
}

// leaveForCooking remembers the view on the page as the one the recipe is opened from.
func (m *Model) leaveForCooking() {
	switch m.view {
	case Cooking:
	case Recipes:
		m.from = Recipes
	default:
		m.from = Plan
	}
}

// CookFrom is the view the open recipe was opened from: Recipes, or Plan for any other.
func (m *Model) CookFrom() View {
	if m.from == Recipes {
		return Recipes
	}
	return Plan
}

func (m *Model) feedFor(v View) *Feed {
	switch v {
	case Plan:
		return &m.plan.feed
	case Recipes:
		return &m.recipes.feed
	case Cooking:
		return &m.cook.feed
	}
	return &m.shop.feed
}

// Touched records somebody at the page: the 30-minute memory and the keep-awake cap count from it.
func (m *Model) Touched() {
	now := m.now()
	m.seenAt = now
	if m.cook.c != nil {
		m.cook.c.touched = now
	}
	m.cookSeen()
}

// Seen records the page in view without a touch (the memory, not the keep-awake cap).
func (m *Model) Seen() { m.seenAt = m.now() }

// SetShown is the page coming into view or going out of it (screen.state). Coming back after more than
// Away refetches the view at once, the old data shown meanwhile; after more than Keep the view and the
// recipe are forgotten.
func (m *Model) SetShown(shown bool) {
	now := m.now()
	if shown == m.shown {
		return
	}
	if !shown {
		m.shown = false
		m.hiddenAt = now
		m.seenAt = now
		return
	}
	m.expire()
	m.shown = true
	if !m.hiddenAt.IsZero() && now.Sub(m.hiddenAt) > Away {
		m.feedFor(m.view).refetch()
	}
	m.seenAt = now
	m.cookSeen()
}

// expire forgets the view and the recipe when the page has not been seen for Keep.
func (m *Model) expire() {
	if m.shown || m.seenAt.IsZero() || m.now().Sub(m.seenAt) <= Keep {
		return
	}
	m.view = Shopping
	m.cook = cookState{}
	r := &m.recipes
	r.filter, r.offset, r.searching, r.query = "", 0, false, ""
}

// Tick is the clock moving: what expires does.
func (m *Model) Tick() {
	m.expire()
	now := m.now()
	if !m.shop.undoUntil.IsZero() && !now.Before(m.shop.undoUntil) {
		m.shop.undoID, m.shop.undoUntil = "", time.Time{}
	}
	if !m.shop.noteUntil.IsZero() && !now.Before(m.shop.noteUntil) {
		m.shop.noteUntil = time.Time{}
	}
	if today := dayKey(now); m.shown && m.view == Plan && m.plan.feed.Loaded && m.plan.day != "" &&
		m.plan.day != today && m.plan.rolled != today {
		// The date changed under the plan: fetch it again once for the new day (mealsPlanRoll); a fetch
		// that fails then follows the backoff, as any other.
		m.plan.rolled = today
		m.plan.feed.refetch()
	}
	m.cookSeen()
	m.plan.anchor(m, now)
}

// Nav is the debounce key the step page's moves share (native cookTap and cookGesture's "nav"): Back,
// Next, Start, the dots and a sideways swipe, so a tap and a swipe together turn one page.
const Nav = "nav"

// Debounce is whether a tap on id is a wet finger's second tap (mealsBounce), which is ignored.
func (m *Model) Debounce(id string) bool {
	now := m.now()
	if t, ok := m.bounce[id]; ok && now.Sub(t) < Bounce {
		return true
	}
	// A tap long past is no wet finger's: let it go, so the ids of items and plan entries tapped over
	// weeks of use are not kept.
	for k, t := range m.bounce {
		if now.Sub(t) >= Bounce {
			delete(m.bounce, k)
		}
	}
	m.bounce[id] = now
	return false
}

// Due is the fetches to start now, each marked busy until its result comes back. Nothing is fetched
// while Mealie is not set up. The shopping list is read every 30 s while the page shows it, the plan
// every 5 min while the page shows it, both every 5 min for the card over the clock during its hours
// (Background), the recipe list every 10 min while the page shows it, and a recipe once when opened.
func (m *Model) Due() []Fetch {
	if !m.cfg.Set() {
		return nil
	}
	now := m.now()
	var out []Fetch
	c := m.cfg.Client()
	background := m.Background()
	// The list is read every 30 s while the page shows it and, for the card, every 5 min besides, so the
	// card's "to buy" (and the list's entity) is there after a restart and does not go stale between
	// visits.
	onPage := m.shown && m.view == Shopping
	inBackground := !onPage && background && (!m.shop.feed.Loaded || !now.Before(m.shop.feed.Fetched.Add(PlanEvery)))
	if (onPage || inBackground) && m.shop.feed.due(now) {
		m.shop.feed.Busy = true
		out = append(out, Fetch{Kind: FetchShopping, Gen: m.gen, Started: now, Client: c, Pick: m.shop.pick(m.cfg)})
	}
	if ((m.shown && m.view == Plan) || background) && m.plan.feed.due(now) {
		m.plan.feed.Busy = true
		from := DayStart(now)
		out = append(out, Fetch{Kind: FetchPlan, Gen: m.gen, Started: now, Client: c, From: from, To: from.AddDate(0, 0, PlanDays-1)})
	}
	if m.shown && m.view == Recipes && m.recipes.feed.due(now) {
		m.recipes.feed.Busy = true
		out = append(out, Fetch{Kind: FetchRecipes, Gen: m.gen, Started: now, Client: c})
	}
	// The recipe: once when opened; a retry after a failure only while the page is in view, as the
	// native page fetches only from its frames.
	if m.cook.slug != "" && m.cook.c == nil && !m.cook.gone && m.cook.feed.due(now) && (m.shown || m.cook.feed.Fails == 0) {
		m.cook.feed.Busy = true
		out = append(out, Fetch{Kind: FetchRecipe, Gen: m.gen, Started: now, Client: c, Slug: m.cook.slug})
	}
	return out
}

// Background is whether Mealie is read for the card over the clock now: the card is on and its hours
// (CardShownAt, in the model's zone) are open. Outside them nothing is read unless the page is in view:
// the card is not up, so a read would be for nothing. When the hours open, the plan and the list are
// read at once, as their last read is older than PlanEvery by then (unless the page read them just
// before), and every PlanEvery after.
func (m *Model) Background() bool { return m.cfg.Card && m.cfg.CardShownAt(m.now()) }

// NextDue is the soonest a fetch may be due, for the app's timer; zero when nothing is waited for.
func (m *Model) NextDue() time.Time {
	var t time.Time
	for _, f := range []*Feed{&m.shop.feed, &m.plan.feed, &m.recipes.feed, &m.cook.feed} {
		if !f.Busy && (t.IsZero() || f.Next.Before(t)) {
			t = f.Next
		}
	}
	return t
}

// Retry fetches the view again now, its failures forgotten (the Retry button).
func (m *Model) Retry() {
	f := m.feedFor(m.view)
	f.Fails = 0
	f.refetch()
	m.Touched()
}

// DayStart is midnight at the start of t's day, in t's zone.
func DayStart(t time.Time) time.Time {
	y, mo, d := t.Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, t.Location())
}

func dayKey(t time.Time) string { return t.Format("2006-01-02") }

func trim(s string) string { return strings.TrimSpace(s) }
