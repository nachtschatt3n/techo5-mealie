package model_test

// Regressions found by the reviews of the add-on: the shopping writes' ordering and read-backs, rows
// named by the item rather than its place, and the cooking state's lifetime (native meals_cook.go).

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/modeltest"
)

func listOf(t *testing.T, ids ...string) mealie.List {
	t.Helper()
	type it struct {
		ID      string `json:"id"`
		Note    string `json:"note"`
		Checked bool   `json:"checked"`
	}
	var items []it
	for _, id := range ids {
		items = append(items, it{ID: id, Note: id})
	}
	b, _ := json.Marshal(map[string]any{"id": "L", "name": "L", "listItems": items})
	var l mealie.List
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	return l
}

// A write of replaced settings answering after a write of the new ones went out does not free the new
// one's slot: one write at a time per settings.
func TestStaleWriteKeepsWritingFlag(t *testing.T) {
	m, _ := setup(t)
	m.SetShown(true)
	m.ShoppingDone(m.Due()[0], []mealie.ListSummary{{ID: "L"}}, listOf(t, "a", "b"), nil)
	m.Toggle(model.ItemKey("a"))
	old, ok := m.NextWrite()
	if !ok {
		t.Fatal("no write")
	}
	cfg := m.Config()
	cfg.List = "other"
	m.SetConfig(cfg)
	m.ShoppingDone(m.Due()[0], []mealie.ListSummary{{ID: "L"}}, listOf(t, "a", "b"), nil)
	m.Toggle(model.ItemKey("a"))
	m.Toggle(model.ItemKey("b"))
	if _, ok := m.NextWrite(); !ok {
		t.Fatal("no new write")
	}
	m.WriteDone(old, nil)
	if _, ok := m.NextWrite(); ok {
		t.Error("a second write went out while the first of these settings is still in flight")
	}
}

// A write that succeeds while a poll is in flight has the list read again once the poll lands.
func TestRefetchAfterWriteDuringPoll(t *testing.T) {
	m, clk := setup(t)
	m.SetShown(true)
	m.ShoppingDone(m.Due()[0], []mealie.ListSummary{{ID: "L"}}, listOf(t, "a"), nil)
	m.Toggle(model.ItemKey("a"))
	w, _ := m.NextWrite()
	clk.Add(30 * time.Second)
	inflight := m.Due()
	if len(inflight) != 1 {
		t.Fatalf("poll not due: %d", len(inflight))
	}
	clk.Add(100 * time.Millisecond)
	m.WriteDone(w, nil)
	if len(m.Due()) != 0 {
		t.Fatal("two reads of the list at once")
	}
	clk.Add(100 * time.Millisecond)
	m.ShoppingDone(inflight[0], []mealie.ListSummary{{ID: "L"}}, listOf(t, "a"), nil)
	if len(m.Due()) != 1 {
		t.Error("no read after a write succeeded: the read-back was swallowed by the poll in flight")
	}
}

// A row is named by its item, not its place: a fetch that lands between the page drawing an item and
// the tap on it (an item added on a phone) does not make the tap check another.
func TestToggleByKeyAfterRefetch(t *testing.T) {
	m, clk := setup(t)
	m.SetShown(true)
	m.ShoppingDone(m.Due()[0], []mealie.ListSummary{{ID: "L"}}, listOf(t, "milk"), nil)
	k := m.Snapshot("x").Shop.Groups[0].Items[0].Key // the page shows item_<k> = milk
	clk.Add(30 * time.Second)
	m.ShoppingDone(m.Due()[0], []mealie.ListSummary{{ID: "L"}}, listOf(t, "eggs", "milk"), nil)
	if !m.Toggle(k) {
		t.Fatal("the tap did nothing")
	}
	if w, _ := m.NextWrite(); w.Item.ID != "milk" {
		t.Errorf("the tap on milk wrote %q", w.Item.ID)
	}
	// An item gone from the list: the tap does nothing.
	clk.Add(30 * time.Second)
	m.ShoppingDone(m.Due()[0], []mealie.ListSummary{{ID: "L"}}, listOf(t, "eggs"), nil)
	if m.Toggle(model.ItemKey("bread")) {
		t.Error("a tap on an item no longer there wrote")
	}
}

// Recipe X opened, then Y, then X again while X's first read is on its way: both reads of X land, and
// the second does not wipe what was done in between (mealsCookOpen keeps the same recipe).
func TestSecondReadKeepsCooking(t *testing.T) {
	m, _ := setup(t)
	m.SetShown(true)
	m.OpenRecipe("tomato-soup", 1)
	var first model.Fetch
	for _, f := range m.Due() {
		if f.Kind == model.FetchRecipe {
			first = f
		}
	}
	m.OpenRecipe("lentil-curry", 1)
	m.OpenRecipe("tomato-soup", 1)
	var second model.Fetch
	for _, f := range m.Due() {
		if f.Kind == model.FetchRecipe {
			second = f
		}
	}
	if second.Slug == "" {
		t.Fatal("no second read")
	}
	modeltest.Reply(m, first, nil)
	if m.Open() == nil {
		t.Fatal("the first read did not open the recipe")
	}
	m.Open().Go(2)
	modeltest.Reply(m, second, nil)
	if c := m.Open(); c == nil || c.Step() != 2 {
		t.Error("the second read of the same recipe reset the step")
	}
}

// The Cooking chip goes 30 min after the Cooking view was last in view or touched, even with the page
// up on another view (cookShown), and comes back with nothing to switch to.
func TestCookingChipExpires(t *testing.T) {
	m, clk := setup(t)
	m.SetShown(true)
	m.OpenRecipe("tomato-soup", 1)
	modeltest.Answer(m)
	m.SetView(model.Shopping)
	clk.Add(29 * time.Minute)
	m.Tick()
	if !m.Snapshot("").CookShown {
		t.Fatal("the chip went within 30 min")
	}
	clk.Add(2 * time.Minute)
	m.Tick()
	if m.Snapshot("").CookShown || m.SetView(model.Cooking) {
		t.Error("the chip is still there 31 min after Cooking was last seen")
	}
	if _, ok := m.Remembered(); ok {
		t.Error("show cooking would go back to a recipe whose chip is gone")
	}
}

// A view switched to is read only when its feed is due (native nextAt), not at every switch.
func TestViewSwitchFetchesOnlyWhenDue(t *testing.T) {
	m, clk := setup(t)
	m.SetShown(true)
	modeltest.Answer(m)
	m.SetView(model.Plan)
	modeltest.Answer(m)
	clk.Add(10 * time.Second)
	m.SetView(model.Shopping)
	if fs := m.Due(); len(fs) != 0 {
		t.Errorf("back on Shopping 10 s after it was read: %v", kinds(fs))
	}
	clk.Add(25 * time.Second)
	if fs := kinds(m.Due()); len(fs) != 1 || fs[0] != model.FetchShopping {
		t.Errorf("Shopping due after 30 s: %v", fs)
	}
}

// A recipe that could not be read is tried again only while the page is in view (native fetches only
// from its frames); the first read goes at once.
func TestRecipeRetryOnlyInView(t *testing.T) {
	m, clk := setup(t)
	m.OpenRecipe("tomato-soup", 1)
	var f model.Fetch
	for _, x := range m.Due() {
		if x.Kind == model.FetchRecipe {
			f = x
		}
	}
	if f.Slug == "" {
		t.Fatal("the first read waited for the page")
	}
	modeltest.Reply(m, f, mealie.ErrUnreachable)
	clk.Add(10 * time.Minute) // past every backoff, within the 30 min the recipe is kept
	for _, x := range m.Due() {
		if x.Kind == model.FetchRecipe {
			t.Fatal("a failed read retried with the page away")
		}
	}
	m.SetShown(true)
	if !func() bool {
		for _, x := range m.Due() {
			if x.Kind == model.FetchRecipe {
				return true
			}
		}
		return false
	}() {
		t.Error("no retry with the page in view")
	}
}
