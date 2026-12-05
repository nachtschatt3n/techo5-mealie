package model_test

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/layout"
	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/modeltest"
)

func setup(t *testing.T) (*model.Model, *modeltest.Clock) {
	t.Helper()
	clk := modeltest.NewClock()
	m := model.New(clk.Now, time.UTC, layout.Of(960, 480))
	cfg := modeltest.Config
	cfg.Card = false // the card's plan poll is tested on its own
	m.SetConfig(cfg)
	return m, clk
}

// key is the row key of the list's item n as fetched.
func key(t *testing.T, m *model.Model, n int) string {
	t.Helper()
	it, ok := m.Item(n)
	if !ok {
		t.Fatalf("no item %d", n)
	}
	return model.ItemKey(it.ID)
}

func kinds(fs []model.Fetch) []model.FetchKind {
	var out []model.FetchKind
	for _, f := range fs {
		out = append(out, f.Kind)
	}
	return out
}

func TestBackoff(t *testing.T) {
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 5 * time.Minute}
	for i, w := range want {
		if got := model.Backoff(i + 1); got != w {
			t.Errorf("Backoff(%d) = %s, want %s", i+1, got, w)
		}
	}
	// Failures in a row wait that long; Retry fetches at once and forgets them.
	m, clk := setup(t)
	m.SetShown(true)
	for i, w := range want {
		fs := m.Due()
		if len(fs) != 1 {
			t.Fatalf("failure %d: %d fetches due", i, len(fs))
		}
		modeltest.Reply(m, fs[0], mealie.ErrUnreachable)
		clk.Add(w - time.Second)
		if len(m.Due()) != 0 {
			t.Fatalf("failure %d: due before %s", i+1, w)
		}
		clk.Add(time.Second)
	}
	modeltest.Reply(m, m.Due()[0], mealie.ErrUnreachable)
	m.Retry()
	fs := m.Due()
	if len(fs) != 1 {
		t.Fatal("Retry did not fetch at once")
	}
	modeltest.Reply(m, fs[0], mealie.ErrUnreachable)
	clk.Add(30 * time.Second)
	if len(m.Due()) != 1 {
		t.Error("after Retry the backoff did not start again at 30 s")
	}
}

func TestPolling(t *testing.T) {
	m, clk := setup(t)
	if len(m.Due()) != 0 {
		t.Fatal("fetches while the page is not shown")
	}
	m.SetShown(true)
	first := m.Due()
	if got := kinds(first); !slices.Equal(got, []model.FetchKind{model.FetchShopping}) {
		t.Fatalf("shown on Shopping: %v", got)
	}
	modeltest.Reply(m, first[0], nil)
	clk.Add(29 * time.Second)
	if len(m.Due()) != 0 {
		t.Fatal("Shopping fetched before 30 s")
	}
	clk.Add(time.Second)
	if fs := m.Due(); len(fs) != 1 {
		t.Fatalf("Shopping not fetched at 30 s: %v", kinds(fs))
	} else {
		modeltest.Reply(m, fs[0], nil)
	}
	m.SetView(model.Plan)
	plan := m.Due()
	if got := kinds(plan); !slices.Equal(got, []model.FetchKind{model.FetchPlan}) {
		t.Fatalf("on Plan: %v", got)
	}
	modeltest.Reply(m, plan[0], nil)
	clk.Add(4 * time.Minute)
	if len(m.Due()) != 0 {
		t.Fatal("Plan fetched before 5 min")
	}
	clk.Add(time.Minute)
	modeltest.Answer(m)

	// Hidden: nothing; back within 15 s: nothing new; back after more than 15 s: at once.
	m.SetShown(false)
	clk.Add(10 * time.Minute)
	if len(m.Due()) != 0 {
		t.Fatal("fetches while hidden")
	}
	m.SetShown(true)
	if len(m.Due()) != 1 {
		t.Fatal("a reopening after 10 min did not fetch")
	}
	m2, clk2 := setup(t)
	m2.SetShown(true)
	modeltest.Answer(m2)
	clk2.Add(10 * time.Second)
	m2.SetShown(false)
	clk2.Add(10 * time.Second)
	m2.SetShown(true)
	if len(m2.Due()) != 0 {
		t.Error("a reopening within 15 s fetched before it was due")
	}
	clk2.Add(10 * time.Second)
	if len(m2.Due()) != 1 {
		t.Error("due at 30 s after a short reopening")
	}

	// The card polls the plan and the list without the page: at once after a start, then every 5 min.
	m3, clk3 := setup(t)
	cfg := modeltest.Config
	m3.SetConfig(cfg)
	due := m3.Due()
	if got := kinds(due); !slices.Equal(got, []model.FetchKind{model.FetchShopping, model.FetchPlan}) {
		t.Errorf("with the card on, hidden: %v", got)
	}
	for _, f := range due {
		modeltest.Reply(m3, f, nil)
	}
	clk3.Add(4 * time.Minute)
	if got := kinds(m3.Due()); len(got) != 0 {
		t.Errorf("hidden, 4 min after a fetch: %v", got)
	}
	clk3.Add(time.Minute)
	if got := kinds(m3.Due()); !slices.Equal(got, []model.FetchKind{model.FetchShopping, model.FetchPlan}) {
		t.Errorf("hidden, 5 min after a fetch: %v", got)
	}
}

func TestMemory(t *testing.T) {
	m, clk := setup(t)
	m.SetShown(true)
	m.OpenRecipe("tomato-soup", 1)
	modeltest.Answer(m)
	m.SetShown(false)
	clk.Add(29 * time.Minute)
	if slug, ok := m.Remembered(); !ok || slug != "tomato-soup" {
		t.Fatal("the recipe is forgotten within 30 min")
	}
	m.SetShown(true)
	if m.View() != model.Cooking || m.Open() == nil {
		t.Fatal("the view is not kept within 30 min")
	}
	m.SetShown(false)
	clk.Add(31 * time.Minute)
	if _, ok := m.Remembered(); ok {
		t.Fatal("the recipe is remembered after 31 min")
	}
	m.SetShown(true)
	if m.View() != model.Shopping || m.Open() != nil || m.Snapshot("").CookShown {
		t.Fatal("the view and recipe are not forgotten after 30 min away")
	}

	// A change of server drops everything.
	m.OpenRecipe("tomato-soup", 1)
	modeltest.Answer(m)
	gen := m.Gen()
	cfg := modeltest.Config
	cfg.Token = "another"
	if !m.SetConfig(cfg) || m.Gen() == gen || m.Open() != nil || m.View() != model.Shopping {
		t.Fatal("a new token kept the recipe")
	}
	if s := m.Snapshot(""); s.Shop.Loaded || s.Plan.Loaded {
		t.Fatal("a new token kept the data")
	}
	cfg.KeepAwake = false
	if m.SetConfig(cfg) {
		t.Error("keep-awake alone counts as a new server")
	}
}

// Regression: the native page dropped the Cooking chip 30 min after the recipe was opened, however
// long it had been cooked since. The add-on keeps it while the page is up.
func TestCookingPastThirtyMinutes(t *testing.T) {
	m, clk := setup(t)
	m.SetShown(true)
	m.OpenRecipe("tomato-soup", 1)
	modeltest.Answer(m)
	for range 9 {
		clk.Add(10 * time.Minute)
		m.Tick()
	}
	if s := m.Snapshot(""); !s.CookShown || s.View != model.Cooking || m.Open() == nil {
		t.Fatal("the Cooking chip went after 90 min of cooking")
	}
}

func TestChecking(t *testing.T) {
	m, clk := setup(t)
	m.SetShown(true)
	modeltest.Answer(m)
	onions, _ := m.Item(0)
	if onions.Text() != "2 onions" || m.Checked(onions) {
		t.Fatal("fixture")
	}
	m.Toggle(key(t, m, 0))
	if !m.Checked(onions) {
		t.Fatal("the check is not shown at once")
	}
	s := m.Snapshot("")
	if !s.Shop.Undo || s.Shop.ToBuy != 4 {
		t.Fatalf("after a check: undo %v, to buy %d", s.Shop.Undo, s.Shop.ToBuy)
	}
	w, ok := m.NextWrite()
	if !ok || !w.Checked || w.Item.ID != "a" {
		t.Fatalf("the write is %+v", w)
	}
	if _, ok := m.NextWrite(); ok {
		t.Fatal("a second write went out while one is in flight")
	}
	// A fetch that started before the write was answered does not undo the check (no flicker).
	early := m.Due()
	clk.Add(time.Second)
	m.WriteDone(w, nil)
	for _, f := range early {
		modeltest.Reply(m, f, nil) // the fixture still has it unchecked
	}
	if !m.Checked(onions) {
		t.Fatal("a fetch from before the write flickered the check")
	}
	// The refetch the write asked for, started after it, lands: Mealie's value (still unchecked in the
	// fixture) is shown again.
	clk.Add(time.Second)
	modeltest.Answer(m)
	if m.Checked(onions) {
		t.Fatal("a fetch after the write did not take Mealie's value")
	}

	// Undo only for a check, only within 5 s.
	m.Toggle(key(t, m, 0))
	clk.Add(4 * time.Second)
	if !m.Undo() || m.Checked(onions) {
		t.Fatal("Undo within 5 s did not uncheck")
	}
	if m.Snapshot("").Shop.Undo {
		t.Fatal("Undo is offered after an uncheck")
	}
	m.Toggle(key(t, m, 0))
	clk.Add(5 * time.Second)
	m.Tick()
	if m.Undo() || m.Snapshot("").Shop.Undo {
		t.Fatal("Undo after 5 s")
	}

	// A failed write reverts and shows the note for 5 s.
	m2, clk2 := setup(t)
	m2.SetShown(true)
	modeltest.Answer(m2)
	m2.Toggle(key(t, m2, 1))
	w2, _ := m2.NextWrite()
	m2.WriteDone(w2, mealie.ErrUnreachable)
	tom, _ := m2.Item(1)
	s2 := m2.Snapshot("")
	if m2.Checked(tom) || !s2.Shop.Failed || s2.Shop.Undo {
		t.Fatalf("after a failed write: checked %v, note %v, undo %v", m2.Checked(tom), s2.Shop.Failed, s2.Shop.Undo)
	}
	clk2.Add(5 * time.Second)
	m2.Tick()
	if m2.Snapshot("").Shop.Failed {
		t.Error("the failure note outlived 5 s")
	}
}

// A check of an item Mealie no longer has puts the box back and reads the list again, without the
// "Couldn't save" note: trying again cannot help.
func TestCheckingAGoneItem(t *testing.T) {
	m, _ := setup(t)
	m.SetShown(true)
	modeltest.Answer(m)
	m.Toggle(key(t, m, 1))
	w, _ := m.NextWrite()
	if len(m.Due()) != 0 {
		t.Fatal("a fetch is due before the write is answered")
	}
	m.WriteDone(w, mealie.ErrNotFound)
	tom, _ := m.Item(1)
	if s := m.Snapshot(""); m.Checked(tom) || s.Shop.Failed || s.Shop.Undo {
		t.Fatalf("checked %v, note %v, undo %v", m.Checked(tom), s.Shop.Failed, s.Shop.Undo)
	}
	if len(m.Due()) == 0 {
		t.Error("the list is not read again")
	}
}

func TestChooseList(t *testing.T) {
	lists := []mealie.ListSummary{{ID: "L1", Name: "Weekly"}, {ID: "L2", Name: "Party"}, {ID: "L3", Name: ""}}
	for _, c := range []struct {
		name string
		pick model.ListPick
		want string
	}{
		{"first", model.ListPick{}, "L1"},
		{"saved id", model.ListPick{Setting: "L2"}, "L2"},
		{"saved name", model.ListPick{Setting: "party"}, "L2"},
		{"saved gone", model.ListPick{Setting: "L9"}, "L1"},
		{"picked", model.ListPick{Picked: "L3", PickedFor: "L2", Setting: "L2"}, "L3"},
		{"picked against another setting", model.ListPick{Picked: "L3", PickedFor: "", Setting: "L2"}, "L2"},
		{"picked gone", model.ListPick{Picked: "L9", PickedFor: "L2", Setting: "L2"}, "L2"},
	} {
		if got, _ := model.ChooseList(lists, c.pick); got.ID != c.want {
			t.Errorf("%s: %s, want %s", c.name, got.ID, c.want)
		}
	}
	if _, ok := model.ChooseList(nil, model.ListPick{}); ok {
		t.Error("a list chosen from none")
	}
	// The chip cycles, and the next fetch reads the list picked.
	m, _ := setup(t)
	m.SetShown(true)
	modeltest.Answer(m)
	if !m.NextList() {
		t.Fatal("the chip does not cycle two lists")
	}
	modeltest.Answer(m)
	if m.ListName("x") != "Party" {
		t.Fatalf("after the chip: %s", m.ListName("x"))
	}
}

func TestPlanDates(t *testing.T) {
	m, clk := setup(t)
	m.SetShown(true)
	m.SetView(model.Plan)
	modeltest.Answer(m)
	if m.PlanWindow() != 1 {
		t.Fatalf("the window starts at %d, not Today", m.PlanWindow())
	}
	if !m.SlidePlan(-1) || m.PlanWindow() != 0 || m.SlidePlan(-1) {
		t.Fatal("the week card is not one to the left, or the strip slides past it")
	}
	for range 10 {
		m.SlidePlan(1)
	}
	if n := len(m.PlanCols()); m.PlanWindow() != n-3 {
		t.Fatalf("the window ends at %d of %d", m.PlanWindow(), n)
	}
	// Midnight: one refetch for the new day, and the window back on Today.
	clk.T = time.Date(2026, 11, 24, 0, 0, 1, 0, time.UTC)
	m.Tick()
	fs := m.Due()
	if len(fs) != 1 || fs[0].From.Format("2006-01-02") != "2026-11-24" {
		t.Fatalf("the new day fetched %v", fs)
	}
	modeltest.Reply(m, fs[0], nil)
	m.Tick()
	if len(m.Due()) != 0 {
		t.Fatal("the new day fetched more than once")
	}
	if c := m.PlanCols()[m.PlanWindow()]; !c.Today || c.Date.Day() != 24 {
		t.Fatalf("the window is on %v", c.Date)
	}
}

func TestStepperBounds(t *testing.T) {
	for _, c := range []struct {
		name                string
		base, scale         float64
		value, lo, hi, step float64
		more, less          float64 // the value after a + from the start, and a − from there
	}{
		{"4 servings", 4, 1, 4, 1, 16, 1, 5, 4},
		{"from the plan's scale", 4, 1.5, 6, 1, 16, 1, 7, 6},
		{"no base", 0, 1.5, 1.5, 0.5, 4, 0.5, 2, 1.5},
		// As native (rescale): + from 0.5 servings is round(0.5)+1 = 2 whole servings, the most (4x).
		{"base 0.5", 0.5, 1, 0.5, 0.5, 2, 1, 2, 1},
		{"base 2.5", 2.5, 1, 2.5, 1, 10, 1, 4, 3},
	} {
		r := mealie.Recipe{}
		r.Slug, r.RecipeServings = "x", c.base
		m, _ := setup(t)
		m.SetShown(true)
		m.OpenLoaded(r, "x", c.scale)
		ck := m.Open()
		v, lo, hi, st := ck.Bounds()
		if v != c.value || lo != c.lo || hi != c.hi || st != c.step {
			t.Errorf("%s: bounds %v %v %v %v", c.name, v, lo, hi, st)
		}
		ck.More()
		if v, _, _, _ = ck.Bounds(); v != c.more {
			t.Errorf("%s: + gives %v, want %v", c.name, v, c.more)
		}
		ck.Less()
		if v, _, _, _ = ck.Bounds(); v != c.less {
			t.Errorf("%s: − gives %v, want %v", c.name, v, c.less)
		}
		for range 50 {
			ck.Less()
		}
		if v, _, _, _ = ck.Bounds(); v != c.lo {
			t.Errorf("%s: the least is %v, want %v", c.name, v, c.lo)
		}
		for range 50 {
			ck.More()
		}
		if v, _, _, _ = ck.Bounds(); v != c.hi {
			t.Errorf("%s: the most is %v, want %v", c.name, v, c.hi)
		}
	}
}

func TestNavigation(t *testing.T) {
	m, _ := setup(t)
	m.SetShown(true)
	m.OpenRecipe("tomato-soup", 1)
	modeltest.Answer(m)
	c := m.Open()
	if c.Back() || c.Step() != 0 {
		t.Fatal("Back moved off the overview")
	}
	for i := 1; i <= 3; i++ {
		if !c.Next() || c.Step() != i {
			t.Fatalf("Next %d", i)
		}
	}
	if c.Next() || c.Step() != 3 || !c.Last() {
		t.Fatal("Next wrapped or passed the last step")
	}
	c.Go(99)
	if c.Step() != 3 {
		t.Fatal("Go(99)")
	}
	m.Finish()
	if s := m.Snapshot(""); s.View != model.Plan || s.CookShown || m.Open() != nil {
		t.Fatal("Finish did not go to Plan and drop the Cooking chip")
	}
	if m.SetView(model.Cooking) {
		t.Fatal("Cooking without a recipe")
	}
}

func TestTimers(t *testing.T) {
	m, _ := setup(t)
	m.SetShown(true)
	m.OpenRecipe("tomato-soup", 1)
	modeltest.Answer(m)
	if _, ok := m.StepTimer(0); ok {
		t.Fatal("a timer on the overview")
	}
	m.Open().Go(2)
	ts, ok := m.StepTimer(0)
	if !ok || ts.Name != "Tomato soup 2" || ts.D != 20*time.Minute {
		t.Fatalf("step 2's timer %+v", ts)
	}
	m.TimerStarted(ts, "local:1")
	if _, ok := m.StepTimer(0); ok {
		t.Fatal("a pill started twice")
	}
	p := m.Open().Pills()[0]
	if p.Timer != "local:1" || p.Started.IsZero() || p.Done {
		t.Fatalf("pill %+v", p)
	}
	if !m.TimerEnded("local:1") || !m.Open().Pills()[0].Done {
		t.Fatal("a rung timer is not done")
	}
	// Names: the summary when short, else "<Recipe> N" cut to 24.
	for _, c := range []struct {
		summary, recipe string
		n               int
		want            string
	}{
		{"Simmer", "Lentil curry", 2, "Simmer"},
		{"A summary much longer than twenty-four", "Lentil curry", 2, "Lentil curry 2"},
		{"", "A recipe with a really long name indeed", 12, "A recipe with a really l"},
		{"", "", 3, "3"},
	} {
		if got := model.TimerName(mealie.Step{Summary: c.summary}, c.recipe, c.n); got != c.want {
			t.Errorf("TimerName(%q, %q, %d) = %q, want %q", c.summary, c.recipe, c.n, got, c.want)
		}
	}
}

// A step's duration over a day (the daemon's longest timer) gives no pill of its own, which could not
// start: the times in its text do instead. A day itself is a pill.
func TestPillDurationOverADay(t *testing.T) {
	if mealie.MaxDuration != api.MaxTimer {
		t.Fatalf("mealie.MaxDuration %v is not the daemon's MaxTimer %v", mealie.MaxDuration, api.MaxTimer)
	}
	m, _ := setup(t)
	m.SetShown(true)
	m.OpenRecipe("tomato-soup", 1)
	modeltest.Answer(m)
	c := m.Open()
	c.Go(2)
	text := c.Pills()
	if len(text) != 1 || text[0].D != 20*time.Minute {
		t.Fatalf("fixture: step 2's pills %+v", text)
	}
	for secs, want := range map[int]time.Duration{172800: 20 * time.Minute, 86401: 20 * time.Minute,
		86400: 24 * time.Hour, math.MaxInt: 20 * time.Minute} {
		c.Recipe.Steps[1].DurationSeconds = secs
		if p := c.Pills(); len(p) != 1 || p[0].D != want {
			t.Errorf("durationSeconds %d: pills %+v, want %v", secs, p, want)
		}
	}
	c.Recipe.Steps[1].DurationSeconds = 86400
	if ts, ok := m.StepTimer(0); !ok || ts.D > api.MaxTimer {
		t.Errorf("a day's timer %+v %v", ts, ok)
	}
}

func TestAwake(t *testing.T) {
	m, clk := setup(t)
	m.SetShown(true)
	if m.WantAwake() {
		t.Fatal("awake on Shopping")
	}
	m.OpenRecipe("tomato-soup", 1)
	modeltest.Answer(m)
	if !m.WantAwake() {
		t.Fatal("not awake while cooking")
	}
	clk.Add(2*time.Hour + 59*time.Minute)
	if !m.WantAwake() {
		t.Fatal("let go before 3 h")
	}
	m.Touched()
	clk.Add(2 * time.Hour)
	if !m.WantAwake() {
		t.Fatal("a touch did not start the 3 h again")
	}
	clk.Add(time.Hour)
	if m.WantAwake() {
		t.Fatal("held past 3 h without a touch")
	}
	m.Touched()
	m.SetView(model.Plan)
	if m.WantAwake() {
		t.Fatal("held off Cooking")
	}
	m.SetView(model.Cooking)
	cfg := m.Config()
	cfg.KeepAwake = false
	m.SetConfig(cfg)
	if m.WantAwake() {
		t.Fatal("held with keep-awake off")
	}
	cfg.KeepAwake = true
	m.SetConfig(cfg)
	m.SetShown(false)
	if m.WantAwake() {
		t.Fatal("held with the page away")
	}
	m.SetShown(true)
	m.Finish()
	if m.WantAwake() {
		t.Fatal("held after Finish")
	}
}

func TestRecipeErrors(t *testing.T) {
	m, clk := setup(t)
	m.SetShown(true)
	m.OpenRecipe("gone-one", 1)
	modeltest.Answer(m)
	if !m.Gone() {
		t.Fatal("a 404 is not the gone page")
	}
	m.OpenRecipe("tomato-soup", 1)
	f := m.Due()
	modeltest.Reply(m, f[0], mealie.ErrUnreachable)
	if m.Open() != nil || m.RecipeFeed().Err == nil {
		t.Fatal("a failed read opened a recipe")
	}
	clk.Add(30 * time.Second)
	modeltest.Answer(m)
	if m.Open() == nil {
		t.Fatal("the read was not tried again")
	}
	// A result for a recipe no longer open is dropped.
	m.OpenRecipe("pancakes", 1)
	old := model.Fetch{Kind: model.FetchRecipe, Gen: m.Gen(), Slug: "tomato-soup"}
	r, _ := modeltest.Recipe("tomato-soup")
	m.RecipeDone(old, r, nil)
	if c := m.Open(); c != nil && c.Recipe.Slug == "tomato-soup" {
		t.Fatal("a late result replaced the recipe opened since")
	}
	_ = errors.New
}

// A plan entry's key is its Mealie id; one with none, or with an id that came already, gets a hashed
// key of its own, so no two rows share a name.
func TestPlanKeys(t *testing.T) {
	soup := &mealie.RecipeSummary{Slug: "soup", Name: "Soup"}
	d := model.BuildPlan(mealie.Client{}, time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), []mealie.Entry{
		{ID: 7, Date: "2026-11-23", Type: "dinner", Recipe: soup},
		{ID: 7, Date: "2026-11-23", Type: "dinner", Recipe: soup},
		{Date: "2026-11-23", Type: "lunch", Recipe: soup},
		{Date: "2026-11-23", Type: "lunch", Recipe: soup},
	})
	seen := map[string]bool{}
	for _, e := range d.Days[0] {
		if e.Key == "" || seen[e.Key] {
			t.Errorf("key %q given twice or empty", e.Key)
		}
		seen[e.Key] = true
	}
	if !seen["7"] || len(seen) != 4 {
		t.Errorf("keys %v", seen)
	}
}

// The card's hours: from CardFrom:00 up to CardUntil:00, over midnight when CardFrom is the later, all day
// with the same hour twice or 0 to 24.
func TestCardShownAt(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 4, h, m, 0, 0, time.UTC) }
	for _, tc := range []struct {
		from, until int
		t           time.Time
		want        bool
	}{
		{12, 22, at(11, 59), false}, {12, 22, at(12, 0), true}, {12, 22, at(21, 59), true}, {12, 22, at(22, 0), false},
		{12, 22, at(2, 45), false}, {20, 2, at(23, 0), true}, {20, 2, at(1, 59), true}, {20, 2, at(2, 0), false},
		{20, 2, at(12, 0), false}, {0, 24, at(3, 0), true}, {7, 7, at(3, 0), true}, {0, 12, at(0, 0), true},
		{0, 12, at(12, 0), false},
	} {
		c := model.Config{CardFrom: tc.from, CardUntil: tc.until}
		if got := c.CardShownAt(tc.t); got != tc.want {
			t.Errorf("%d to %d at %s: %v, want %v", tc.from, tc.until, tc.t.Format("15:04"), got, tc.want)
		}
	}
}

// The card's hours are wall-clock hours in the zone, so a day the clocks change keeps them: the same
// UTC instant is another local hour after the change, the hour skipped in spring is never in them, and
// the hour that comes twice in the autumn is in them both times.
func TestCardShownAtAcrossDST(t *testing.T) {
	zone := func(name string) *time.Location {
		l, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	berlin, chicago := zone("Europe/Berlin"), zone("America/Chicago")
	utc := func(y int, mo time.Month, d, h, m int) time.Time { return time.Date(y, mo, d, h, m, 0, 0, time.UTC) }
	for _, tc := range []struct {
		name        string
		from, until int
		t           time.Time
		want        bool
	}{
		// Berlin goes from CET (+1) to CEST (+2) at 01:00 UTC on 2027-03-28.
		{"11:00 UTC the day before is 12:00 CET", 12, 22, utc(2027, 3, 27, 11, 0).In(berlin), true},
		{"10:30 UTC on the day is 12:30 CEST", 12, 22, utc(2027, 3, 28, 10, 30).In(berlin), true},
		{"09:59 UTC on the day is 11:59 CEST", 12, 22, utc(2027, 3, 28, 9, 59).In(berlin), false},
		{"20:00 UTC on the day is 22:00 CEST", 12, 22, utc(2027, 3, 28, 20, 0).In(berlin), false},
		{"the skipped hour: 00:59 UTC is 01:59 CET", 2, 3, utc(2027, 3, 28, 0, 59).In(berlin), false},
		{"the skipped hour: 01:00 UTC is 03:00 CEST", 2, 3, utc(2027, 3, 28, 1, 0).In(berlin), false},
		// Berlin goes back from CEST to CET at 01:00 UTC on 2026-10-25: 02:00 to 03:00 local comes twice.
		{"the first 02:30 (CEST)", 2, 3, utc(2026, 10, 25, 0, 30).In(berlin), true},
		{"the second 02:30 (CET)", 2, 3, utc(2026, 10, 25, 1, 30).In(berlin), true},
		{"03:00 CET after it", 2, 3, utc(2026, 10, 25, 2, 0).In(berlin), false},
		{"over midnight, the night of the change", 20, 2, utc(2026, 10, 24, 23, 30).In(berlin), true},
		{"over midnight, its end the second time", 20, 2, utc(2026, 10, 25, 1, 0).In(berlin), false},
		// Chicago goes from CST (-6) to CDT (-5) at 08:00 UTC on 2027-03-14.
		{"17:59 UTC is 11:59 CST the day before", 12, 22, utc(2027, 3, 13, 17, 59).In(chicago), false},
		{"17:00 UTC is 12:00 CDT on the day", 12, 22, utc(2027, 3, 14, 17, 0).In(chicago), true},
		{"03:00 UTC is 22:00 CDT on the day", 12, 22, utc(2027, 3, 15, 3, 0).In(chicago), false},
		{"all day stays all day", 9, 9, utc(2027, 3, 14, 8, 30).In(chicago), true},
	} {
		c := model.Config{CardFrom: tc.from, CardUntil: tc.until}
		if got := c.CardShownAt(tc.t); got != tc.want {
			t.Errorf("%s (%d to %d, %s): %v, want %v", tc.name, tc.from, tc.until, tc.t.Format("2006-01-02 15:04 MST"), got, tc.want)
		}
	}
}

// test/fake/run.sh taps the fixtures' "2 onions" (Mealie id "a") by its row id, which is this key.
func TestItemKeyOfTheScriptedRun(t *testing.T) {
	if got := model.ItemKey("a"); got != "dc4c8601ec8c" {
		t.Errorf("ItemKey(a) = %s: update test/fake/run.sh", got)
	}
}

// A time zone set after the plan was fetched finds today's card and tonight's meal at once, in the new
// zone's today, and fetches the plan again for it; a fetch started before the change lands after it
// the same way.
func TestTimeZoneChangeKeepsThePlansDays(t *testing.T) {
	m, clk := setup(t)
	clk.T = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	m.SetShown(true)
	m.SetView(model.Plan)
	modeltest.Answer(m)
	today := func() (int, bool) {
		for _, c := range m.PlanCols() {
			if c.Today {
				return c.Date.Day(), true
			}
		}
		return 0, false
	}
	zone := func(name string) *time.Location {
		l, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}

	m.SetLoc(zone("Europe/Berlin")) // 13:00 on the 23rd
	if d, ok := today(); !ok || d != 23 {
		t.Errorf("Berlin: today's card %d %v, want the 23rd", d, ok)
	}
	if e, ok := m.TonightFromPlan(); !ok || e.Name() != "Lentil curry" {
		t.Errorf("Berlin: tonight %q %v, want Lentil curry", e.Name(), ok)
	}
	fs := m.Due()
	if len(fs) != 1 || fs[0].Kind != model.FetchPlan {
		t.Fatalf("Berlin: due %v, want the plan fetched again", fs)
	}

	// The fetch started in Berlin lands after a change to +14, where it is the 24th already.
	m.SetLoc(zone("Pacific/Kiritimati")) // 02:00 on the 24th
	modeltest.Reply(m, fs[0], nil)
	if d, ok := today(); !ok || d != 24 {
		t.Errorf("+14: today's card %d %v, want the 24th", d, ok)
	}
	for _, c := range m.PlanCols() {
		if !c.Week && c.Date.Day() == 23 {
			t.Errorf("+14: yesterday's card is still shown")
		}
	}
}
