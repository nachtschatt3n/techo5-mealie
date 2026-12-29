package scene_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/hosttest"
	"github.com/nachtschatt3n/techo5-mealie/internal/layout"
	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/modeltest"
	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
)

var update = flag.Bool("update", false, "write the golden scenes anew")

// screens are the layouts every case is drawn at: the Show 5, the Show 8, and a panel held upright.
var screens = []struct {
	name string
	w, h int
}{{"short", 960, 480}, {"tall", 1280, 800}, {"portrait", 800, 1280}}

func newModel(t *testing.T, w, h int) (*model.Model, *modeltest.Clock) {
	t.Helper()
	clk := modeltest.NewClock()
	m := model.New(clk.Now, clk.T.Location(), layout.Of(w, h))
	m.SetConfig(modeltest.Config)
	m.SetShown(true)
	return m, clk
}

// due is the one fetch of kind the model has due.
func due(t *testing.T, m *model.Model, kind model.FetchKind) model.Fetch {
	t.Helper()
	for _, f := range m.Due() {
		if f.Kind == kind {
			return f
		}
	}
	t.Fatalf("no fetch of kind %d due", kind)
	return model.Fetch{}
}

// cases are the page's states, each a model made from the fixtures.
var cases = []struct {
	name string
	make func(t *testing.T, m *model.Model, clk *modeltest.Clock)
}{
	{"shopping", func(t *testing.T, m *model.Model, _ *modeltest.Clock) { modeltest.Answer(m) }},
	{"shopping-done-open", func(t *testing.T, m *model.Model, _ *modeltest.Clock) { modeltest.Answer(m); m.FoldDone() }},
	{"shopping-empty", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.ShoppingDone(due(t, m, model.FetchShopping), modeltest.Lists()[:1], mealie.List{ListSummary: mealie.ListSummary{ID: "L1", Name: "Weekly"}}, nil)
	}},
	{"plan", func(t *testing.T, m *model.Model, _ *modeltest.Clock) { m.SetView(model.Plan); modeltest.Answer(m) }},
	{"plan-week", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.SetView(model.Plan)
		modeltest.Answer(m)
		m.SlidePlan(-1)
	}},
	{"plan-empty", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.SetView(model.Plan)
		m.PlanDone(due(t, m, model.FetchPlan), nil, nil)
	}},
	{"recipes", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.SetShown(true)
		m.SetView(model.Recipes)
		modeltest.Answer(m)
	}},
	{"recipes-category", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.SetShown(true)
		m.SetView(model.Recipes)
		modeltest.Answer(m)
		m.FilterRecipes(model.ItemKey("dinner"))
	}},
	{"recipes-search", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.SetView(model.Recipes)
		modeltest.Answer(m)
		m.Search(true, "")
		m.Type("s")
		m.Type("o")
	}},
	{"recipes-search-none", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.SetView(model.Recipes)
		modeltest.Answer(m)
		m.Search(true, "xyz")
	}},
	{"recipes-empty", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.SetShown(true)
		m.SetView(model.Recipes)
		m.RecipesDone(due(t, m, model.FetchRecipes), nil, nil)
	}},
	{"cook-0", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.OpenRecipe("tomato-soup", 1)
		modeltest.Answer(m)
	}},
	{"cook-2", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.OpenRecipe("tomato-soup", 1)
		modeltest.Answer(m)
		m.Open().Go(2)
	}},
	{"cook-2-running", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.OpenRecipe("tomato-soup", 1)
		modeltest.Answer(m)
		m.Open().Go(2)
		ts, ok := m.StepTimer(0)
		if !ok {
			t.Fatal("step 2 has no timer")
		}
		m.TimerStarted(ts, "local:1")
	}},
	{"cook-scaled", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.OpenRecipe("tomato-soup", 1.5)
		modeltest.Answer(m)
	}},
	{"cook-nobase", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.OpenRecipe("pancakes", 1.5)
		modeltest.Answer(m)
		m.Open().Go(2)
	}},
	{"cook-curry-2", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.OpenRecipe("lentil-curry", 1)
		modeltest.Answer(m)
		m.Open().Go(2)
		m.ToggleSheet()
	}},
	{"cook-gone", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		m.OpenRecipe("no-such-recipe", 1)
		modeltest.Answer(m)
	}},
	{"loading", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {}},
	{"token", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		modeltest.Reply(m, due(t, m, model.FetchShopping), mealie.ErrToken)
	}},
	{"https", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		modeltest.Reply(m, due(t, m, model.FetchShopping), mealie.ErrUseHTTPS)
	}},
	{"unreachable", func(t *testing.T, m *model.Model, _ *modeltest.Clock) {
		modeltest.Reply(m, due(t, m, model.FetchShopping), mealie.ErrUnreachable)
	}},
	{"offline", func(t *testing.T, m *model.Model, clk *modeltest.Clock) {
		modeltest.Answer(m)
		clk.Add(model.ShopEvery)
		modeltest.Reply(m, due(t, m, model.FetchShopping), mealie.ErrUnreachable)
	}},
	{"not-set-up", func(t *testing.T, m *model.Model, _ *modeltest.Clock) { m.SetConfig(model.Config{}) }},
}

// page is the case's page and snapshot at w by h in lang, for a device with every feature (the view
// chips in the name bar).
func page(t *testing.T, name string, w, h int, lang string) (api.Block, model.Snapshot) {
	t.Helper()
	return pageFor(t, name, w, h, lang, scene.Full)
}

// oldPage is page for a device without the name bar's chips (v1.6.60): the view chips on the page.
func oldPage(t *testing.T, name string, w, h int, lang string) (api.Block, model.Snapshot) {
	t.Helper()
	return pageFor(t, name, w, h, lang, scene.V1660)
}

// cookPage is page for a device with every feature but the name bar's chips: the view chips on the page,
// where the content tests look for them, and the rest (centered labels, dots, the small stepper) as on a
// development build that has them.
func cookPage(t *testing.T, name string, w, h int, lang string) (api.Block, model.Snapshot) {
	t.Helper()
	f := scene.Full
	f.BarChips = false
	return pageFor(t, name, w, h, lang, f)
}

// pageFor is page for a device with f.
func pageFor(t *testing.T, name string, w, h int, lang string, f scene.Features) (api.Block, model.Snapshot) {
	t.Helper()
	m, clk := newModel(t, w, h)
	for _, c := range cases {
		if c.name == name {
			c.make(t, m, clk)
			s := m.Snapshot("Shopping list")
			return scene.PageFor(s, lang, f), s
		}
	}
	t.Fatalf("no case %s", name)
	return api.Block{}, model.Snapshot{}
}

func TestGoldenAndInvariants(t *testing.T) {
	for _, c := range cases {
		for _, sc := range screens {
			for _, lang := range []string{"en", "de"} {
				name := fmt.Sprintf("%s-%s-%s", c.name, sc.name, lang)
				t.Run(name, func(t *testing.T) {
					b, _ := page(t, c.name, sc.w, sc.h, lang)
					invariants(t, b)
					got, _ := json.MarshalIndent(b, "", " ")
					got = append(got, '\n')
					file := filepath.Join("testdata", "golden", name+".json")
					if *update {
						if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(file, got, 0o644); err != nil {
							t.Fatal(err)
						}
						return
					}
					want, err := os.ReadFile(file)
					if err != nil {
						t.Fatalf("%v (run go test ./internal/scene -update to bless)", err)
					}
					if !bytes.Equal(got, want) {
						t.Errorf("%s differs from its golden; run with -update if the change is meant", name)
					}
				})
			}
		}
	}
}

// invariants are what every page must be: a scene the device takes, within the budgets, with labels
// within 40 characters, no PIN pad, and every tappable id one the app dispatches.
func invariants(t *testing.T, b api.Block) {
	t.Helper()
	if err := api.ValidScene(api.OnPage, b, nil); err != nil {
		t.Fatalf("ValidScene: %v", err)
	}
	raw, _ := api.Marshal(b)
	if len(raw) > api.MaxScene {
		t.Errorf("the scene is %d bytes", len(raw))
	}
	blocks, depth, imgs, digits := 0, 0, 0, 0
	var walk func(x api.Block, d int)
	walk = func(x api.Block, d int) {
		blocks++
		depth = max(depth, d)
		if x.Type == api.BlockImage || (x.Type == api.BlockRow && (x.Name != "" || x.URL != "")) {
			imgs++
		}
		if utf8.RuneCountInString(x.Label) > api.MaxBlockLabel {
			t.Errorf("label %q is over 40", x.Label)
		}
		if (x.Type == api.BlockButton || x.Type == api.BlockChip) && len([]rune(strings.TrimSpace(x.Label))) == 1 &&
			strings.ContainsAny(x.Label, "0123456789") {
			digits++
		}
		tappable := x.Type == api.BlockButton || x.Type == api.BlockChip || x.Type == api.BlockStepper
		if tappable {
			if _, ok := scene.ParseID(x.ID); !ok {
				t.Errorf("tappable %s %q is not in the app's dispatch table", x.Type, x.ID)
			}
		}
		for _, c := range x.Bar {
			walk(c, d+1)
		}
		for _, c := range x.Children {
			walk(c, d+1)
		}
		for _, s := range x.Sections {
			for _, it := range s.Items {
				if it.ID != "" {
					if _, ok := scene.ParseID(it.ID); !ok {
						t.Errorf("list item %q is not in the app's dispatch table", it.ID)
					}
				}
				walk(it, d+2)
			}
		}
	}
	walk(b, 1)
	if blocks > api.MaxBlocks || depth > api.MaxSceneDepth || imgs > api.MaxImages || digits >= api.MaxDigitRun {
		t.Errorf("blocks %d, depth %d, images %d, digit labels %d", blocks, depth, imgs, digits)
	}
}

// find is the first block in b for which ok says so.
func find(b api.Block, ok func(api.Block) bool) (api.Block, bool) {
	if ok(b) {
		return b, true
	}
	for _, c := range b.Children {
		if f, found := find(c, ok); found {
			return f, true
		}
	}
	for _, s := range b.Sections {
		for _, it := range s.Items {
			if f, found := find(it, ok); found {
				return f, true
			}
		}
	}
	return api.Block{}, false
}

func byID(b api.Block, id string) (api.Block, bool) {
	return find(b, func(x api.Block) bool { return x.ID == id })
}

// lists are the list blocks of b, in order.
func lists(b api.Block) []api.Block {
	var out []api.Block
	var walk func(api.Block)
	walk = func(x api.Block) {
		if x.Type == api.BlockList {
			out = append(out, x)
		}
		for _, c := range x.Children {
			walk(c)
		}
	}
	walk(b)
	return out
}

func sectionTexts(s api.Section) []string {
	var out []string
	for _, it := range s.Items {
		out = append(out, hosttest.Texts(it)...)
	}
	return out
}

func TestShoppingContent(t *testing.T) {
	b, _ := oldPage(t, "shopping", 1280, 800, "en")
	chip, ok := byID(b, scene.IDListNext)
	if !ok || chip.Label != "Weekly" || chip.Icon != scene.IconChevronDown {
		t.Fatalf("the list chip is %+v", chip)
	}
	hdr, _ := byID(b, scene.IDHeader)
	if !hosttest.Has(hdr, "5 to buy") || !hosttest.Has(hdr, "updated 09:30") {
		t.Errorf("header says %q", hosttest.Texts(hdr))
	}
	// A 12-hour clock (the clock setting, or an en-US screen) says it the other way.
	if m, _ := newModel(t, 1280, 800); true {
		modeltest.Answer(m)
		m.Hour12 = true
		if h, _ := byID(scene.Page(m.Snapshot(""), "en"), scene.IDHeader); !hosttest.Has(h, "updated 9:30 AM") {
			t.Errorf("12-hour header says %q", hosttest.Texts(h))
		}
	}
	if _, ok := byID(b, scene.IDUndo); ok {
		t.Error("Undo shows without a check")
	}
	ls := lists(b)
	if len(ls) != 2 {
		t.Fatalf("%d lists on a landscape screen, want 2", len(ls))
	}
	var secs []api.Section
	for _, l := range ls {
		secs = append(secs, l.Sections...)
	}
	want := []struct {
		heading, color string
		texts          []string
	}{
		{"", "", []string{"tape"}},
		{"Produce", "dim", []string{"2 onions", "500 g tomatoes"}},
		{"Dairy", "sky", []string{"butter", "1 l milk"}},
		{"", "dim", []string{"► Done (1)"}},
	}
	if len(secs) != len(want) {
		t.Fatalf("%d sections, want %d", len(secs), len(want))
	}
	for i, w := range want {
		if secs[i].Heading != w.heading || secs[i].Color != w.color || !slices.Equal(sectionTexts(secs[i]), w.texts) {
			t.Errorf("section %d is %q %q %q, want %v", i, secs[i].Heading, secs[i].Color, sectionTexts(secs[i]), w)
		}
	}
	if hosttest.Has(b, "salt") {
		t.Error("salt shows while Done is folded")
	}
	if fold, _ := byID(b, scene.IDDoneFold); fold.Icon != "" || !slices.Equal(hosttest.Texts(fold), []string{"► Done (1)"}) {
		t.Errorf("fold %+v", fold)
	}
	open, _ := oldPage(t, "shopping-done-open", 1280, 800, "en")
	if !hosttest.Has(open, "salt") {
		t.Error("salt is missing from the unfolded Done block")
	}
	if salt, _ := byID(open, scene.ItemID(model.ItemKey("d"))); salt.Icon != scene.IconBoxChecked || salt.Children[0].Text != "salt" {
		t.Errorf("salt's box is %+v", salt)
	}
	if fold, _ := byID(open, scene.IDDoneFold); !strings.HasPrefix(fold.Children[0].Text, scene.FoldOpen+" ") {
		t.Errorf("open fold %+v", fold)
	}
	// Every item is a row a line tall, its checkbox an icon (icon-sized since v1.6.60), in a list at
	// small spacing.
	for _, l := range lists(open) {
		if l.Spacing != scene.ListSpacing {
			t.Errorf("list %s spacing %q", l.ID, l.Spacing)
		}
		for _, sec := range l.Sections {
			for _, it := range sec.Items {
				if !strings.HasPrefix(it.ID, "item_") {
					continue
				}
				box := scene.IconBoxOpen
				if it.ID == scene.ItemID(model.ItemKey("d")) {
					box = scene.IconBoxChecked
				}
				if it.Icon != box || len(it.Children) != 1 || it.Children[0].MaxLines != 1 {
					t.Errorf("item %s is %+v", it.ID, it)
				}
			}
		}
	}
	// Landscape: the view chips lead the header; its count is small words. No row of chips of its own.
	if hdr.Children[0].ID != "view_shopping" || !hdr.Children[0].Selected || hdr.Children[1].ID != "view_plan" {
		t.Errorf("header starts %+v", hdr.Children[:2])
	}
	if c, _ := find(hdr, func(x api.Block) bool { return x.Text == "5 to buy" }); c.Size != api.SizeSmall {
		t.Errorf("the count is %+v", c)
	}
	if b.Spacing != "small" || b.Children[0].ID != scene.IDHeader {
		t.Errorf("root spacing %q, first child %q", b.Spacing, b.Children[0].ID)
	}
	// Upright: one list. German: the words are German.
	if p, _ := oldPage(t, "shopping", 800, 1280, "en"); len(lists(p)) != 1 || p.Children[0].Children[0].ID != "view_shopping" || p.Children[1].ID != scene.IDHeader {
		t.Error("an upright screen has more than one list, or the chips are not a row of their own over the header")
	}
	if de, _ := oldPage(t, "shopping", 960, 480, "de"); !hosttest.Has(de, "5 zu kaufen") || !hosttest.Has(de, "Stand 09:30") {
		t.Errorf("German header: %q", hosttest.Texts(de))
	}
	if e, _ := oldPage(t, "shopping-empty", 960, 480, "en"); !hosttest.Has(e, "Nothing to buy") {
		t.Error("an empty list does not say Nothing to buy")
	}
}

func TestPlanContent(t *testing.T) {
	b, _ := oldPage(t, "plan", 960, 480, "en")
	var cards []api.Block
	var walk func(api.Block)
	walk = func(x api.Block) {
		if x.Type == api.BlockCard {
			cards = append(cards, x)
			return
		}
		for _, c := range x.Children {
			walk(c)
		}
	}
	walk(b)
	if len(cards) != 3 {
		t.Fatalf("%d cards, want 3", len(cards))
	}
	if b.Children[0].Children[1].ID != "view_plan" || !b.Children[0].Children[1].Selected || len(b.Children) != 2 {
		t.Errorf("the plan's first row %+v", b.Children[0])
	}
	var heads []string
	for _, c := range cards {
		heads = append(heads, c.Children[0].Text)
	}
	if !slices.Equal(heads, []string{"Today", "Tomorrow", "Wed 25"}) {
		t.Errorf("cards %q", heads)
	}
	if cards[0].Accent != "accent" || cards[1].Accent != "rules" {
		t.Errorf("accents %s %s", cards[0].Accent, cards[1].Accent)
	}
	var types []string
	for _, it := range cards[0].Children[1].Sections[0].Items {
		types = append(types, hosttest.Texts(it)[0])
	}
	if !slices.Equal(types, []string{"Breakfast", "Lunch", "Dinner", "Snack", "Dessert"}) {
		t.Errorf("today's order %q", types)
	}
	long, ok := find(cards[1], func(x api.Block) bool { return strings.HasPrefix(x.Text, "Lentil curry with rice") })
	if !ok || long.MaxLines != 2 {
		t.Errorf("the long name is %+v", long)
	}
	if _, ok := find(cards[2], func(x api.Block) bool { return x.Icon == scene.IconNote }); !ok {
		t.Error("Wed 25's note has no note icon")
	}
	week, _ := oldPage(t, "plan-week", 960, 480, "en")
	if !hosttest.Has(week, "This week") || hosttest.Has(week, "Wed 25") {
		t.Errorf("one card to the right shows %q", hosttest.Texts(week))
	}
	if e, _ := oldPage(t, "plan-empty", 960, 480, "en"); !hosttest.Has(e, "Nothing planned for the next 7 days") {
		t.Error("an empty plan does not say so")
	}
	if p, _ := oldPage(t, "plan", 800, 1280, "en"); !hosttest.Has(p, "Today, November 23") || !hosttest.Has(p, "Wednesday, November 25") {
		t.Errorf("agenda headings %q", hosttest.Texts(p))
	}
}

func TestCookContent(t *testing.T) {
	for _, sc := range screens[:2] {
		b, _ := cookPage(t, "cook-0", sc.w, sc.h, "en")
		checkServings(t, sc.name, b, "4 servings")
		for _, w := range []string{"Tomato soup", "2 onions", "500 g tomatoes", "a pinch of salt", "To serve"} {
			if !hosttest.Has(b, w) {
				t.Errorf("%s: cook-0 lacks %q", sc.name, w)
			}
		}
		if n, _ := byID(b, scene.IDNext); n.Label != "Start" || n.Type != api.BlockChip || !n.Selected || n.Weight != 3 {
			t.Errorf("%s: the overview's button is %+v, want the accent (selected) chip Start at native's width (weight 3)", sc.name, n)
		}
		// Landscape: the photo and the servings under it on the left; on the right the ingredients from
		// the top, and Start at the end of the right column's foot.
		body := b.Children[len(b.Children)-1]
		if len(body.Children) != 2 {
			t.Fatalf("%s: overview body %+v", sc.name, body)
		}
		left, right := body.Children[0], body.Children[1]
		if left.Children[0].Type != api.BlockImage && left.Children[0].Type != api.BlockCard || left.Children[1].ID != scene.IDServings {
			t.Errorf("%s: the left column is not the photo over the servings: %+v", sc.name, left)
		}
		if ing := right.Children[0]; ing.ID != scene.IDIngredients || ing.Children[len(ing.Children)-1].Type != api.BlockList {
			t.Errorf("%s: the right column does not start with the ingredients: %+v", sc.name, right.Children[0])
		}
		if foot := right.Children[len(right.Children)-1]; foot.Children[len(foot.Children)-1].ID != scene.IDNext {
			t.Errorf("%s: Start is not at the right column's bottom end: %+v", sc.name, foot)
		}
		if hosttest.Has(b, "Some amounts aren't scaled") {
			t.Errorf("%s: the not-scaled note at scale 1", sc.name)
		}

		s2, _ := cookPage(t, "cook-2", sc.w, sc.h, "en")
		if !hosttest.Has(s2, "Step 2 of 3") {
			t.Errorf("%s: no Step 2 of 3", sc.name)
		}
		ls := lists(s2)
		if len(ls) != 1 || hosttest.Has(s2, "This step") || ls[0].Sections[0].Heading != "" {
			t.Fatalf("%s: step ingredients %+v", sc.name, ls)
		}
		// Every line once, plain words (no checkbox, no id: nothing to tap), the one the step uses in bold.
		var used []string
		for _, sec := range ls[0].Sections {
			for _, it := range sec.Items {
				if it.Type != api.BlockText || it.ID != "" || it.Icon != "" || it.MaxLines != 2 || strings.HasPrefix(it.Text, scene.BoxOpen) {
					t.Errorf("%s: ingredient %+v", sc.name, it)
				}
				if it.Bold {
					used = append(used, it.Text)
				}
			}
		}
		if !slices.Equal(used, []string{"500 g tomatoes"}) {
			t.Errorf("%s: bold lines %q", sc.name, used)
		}
		// The first row is the view chips alone, the recipe's name not repeated there; the step's words
		// are body words on the short screen and title words on the tall one (native's 29 and 34 units).
		for _, pg := range []api.Block{b, s2} {
			first := pg.Children[0]
			if len(first.Children) != 4 || first.Children[0].ID != "view_shopping" || first.Children[3].ID != "view_cooking" {
				t.Errorf("%s: first row %+v", sc.name, first)
			}
		}
		checkServings(t, sc.name, s2, "4 servings")
		want := ""
		if sc.name == "tall" {
			want = api.SizeTitle
		}
		if st, ok := find(s2, func(x api.Block) bool { return strings.HasPrefix(x.Text, "Add the tomatoes") }); !ok || st.Size != want {
			t.Errorf("%s: the step's words are %+v", sc.name, st)
		}
		if p, _ := byID(s2, "timer_0"); p.Label != "20 minutes" || p.Icon != scene.IconPlay {
			t.Errorf("%s: pill %+v", sc.name, p)
		}
		// The page dots: the host's dots block, one for each page (the overview and three steps), the
		// third lit, four dots' room (4 × 1.4) between Back and Next.
		dots, _ := byID(s2, scene.IDDots)
		if dots.Type != api.BlockDots || dots.Count != 4 || dots.Value == nil || *dots.Value != 2 || math.Abs(dots.Weight-5.6) > 1e-9 {
			t.Errorf("%s: dots %+v", sc.name, dots)
		}
		back, _ := byID(s2, scene.IDBack)
		next, _ := byID(s2, scene.IDNext)
		if back.Label != "Back" || next.Label != "Next" || back.Selected || !next.Selected || back.Icon != "" {
			t.Errorf("%s: foot %+v %+v", sc.name, back, next)
		}
		// Back first and Next last, at native's widths (the host centres their labels), the dots block
		// between them with four dots' room (a landscape step's pane); the host centres its dots in it.
		foot, _ := find(s2, func(x api.Block) bool {
			return x.Type == api.BlockRow && len(x.Children) > 0 && x.Children[0].ID == scene.IDBack
		})
		fk := foot.Children
		if len(fk) != 3 || fk[1].ID != scene.IDDots || fk[2].ID != scene.IDNext || back.Weight != 4 || next.Weight != 4 {
			t.Errorf("%s: foot row %+v", sc.name, fk)
		}
		// Native's band: the photo (the placeholder card here, none put) and "Ingredients" on a tall
		// screen only.
		_, card := find(s2, func(x api.Block) bool { return x.Type == api.BlockCard })
		label := hosttest.Has(s2, "Ingredients")
		if tall := sc.name == "tall"; card != tall || label != tall {
			t.Errorf("%s: the step page's photo band %v and Ingredients label %v", sc.name, card, label)
		}
		// Where the cook is stays at the pane's top in one line, outside the column that scrolls, which
		// holds the step's words alone.
		_, pinned := find(s2, func(x api.Block) bool {
			at := slices.IndexFunc(x.Children, func(y api.Block) bool { return strings.HasPrefix(y.Text, "Step ") })
			if at < 0 || at+1 >= len(x.Children) || x.Children[at].MaxLines != 1 {
				return false
			}
			w := x.Children[at+1]
			return w.Type == api.BlockColumn && w.Weight == 1 && len(w.Children) == 1 &&
				strings.HasPrefix(w.Children[0].Text, "Add the tomatoes")
		})
		if !pinned {
			t.Errorf("%s: the step's header is not one line over a column of the step's words alone", sc.name)
		}
	}
	scaled, _ := cookPage(t, "cook-scaled", 960, 480, "en")
	checkServings(t, "scaled", scaled, "6 servings")
	if !hosttest.Has(scaled, "Some amounts aren't scaled") {
		t.Errorf("scale 1.5: texts %q", hosttest.Texts(scaled))
	}
	nobase, _ := cookPage(t, "cook-nobase", 960, 480, "en")
	checkServings(t, "no base", nobase, "1.5 x")
	if p, _ := byID(nobase, "timer_0"); p.Label != "4:00" {
		t.Errorf("a step's duration is the pill %q", p.Label)
	}
	if n, _ := byID(nobase, scene.IDNext); n.Label != "Finish" {
		t.Errorf("the last step's button is %q", n.Label)
	}
	curry, _ := cookPage(t, "cook-curry-2", 800, 1280, "en")
	if sh, _ := byID(curry, scene.IDSheet); !sh.Selected || sh.Label != "Ingredients (5)" {
		t.Errorf("sheet chip %+v", sh)
	}
	gone, _ := cookPage(t, "cook-gone", 960, 480, "en")
	if f, ok := byID(gone, scene.IDFinish); !ok || f.Label != "Back" || !hosttest.Has(gone, "This recipe is no longer in Mealie") {
		t.Errorf("gone page %q", hosttest.Texts(gone))
	}
}

// checkServings is the servings control in b: the API's stepper, small (a chip's height), its number
// and unit the servings, with no label and no weight; nothing else stands in for it.
func checkServings(t *testing.T, name string, b api.Block, want string) {
	t.Helper()
	st, ok := byID(b, scene.IDServings)
	if !ok || st.Type != api.BlockStepper || st.Value == nil {
		t.Fatalf("%s: no servings stepper: %+v", name, st)
	}
	if got := strconv.FormatFloat(*st.Value, 'f', -1, 64) + " " + st.Unit; got != want {
		t.Errorf("%s: servings %q, want %q", name, got, want)
	}
	if st.Size != api.SizeSmall || st.Label != "" || st.Weight != 0 {
		t.Errorf("%s: the stepper %+v, want a small one with no label and no weight", name, st)
	}
	if _, chips := find(b, func(x api.Block) bool { return x.ID == "servings_less" || x.ID == "servings_more" }); chips {
		t.Errorf("%s: the − and + chips are still there", name)
	}
}

func TestStates(t *testing.T) {
	for _, c := range []struct {
		name, icon, words string
		retry             bool
	}{
		{"loading", scene.IconLoading, "Loading…", false},
		{"token", scene.IconToken, "Mealie refused the token. Check it on the setup page.", false},
		{"https", scene.IconHTTPS, "Use the https address on the setup page.", false},
		{"unreachable", scene.IconUnreachable, "Mealie isn't reachable", true},
		{"not-set-up", scene.IconSetup, "Set up Mealie on the setup page", false},
	} {
		b, _ := page(t, c.name, 960, 480, "en")
		row, ok := find(b, func(x api.Block) bool { return x.Icon == c.icon })
		if !ok || !hosttest.Has(row, c.words) {
			t.Errorf("%s: %q", c.name, hosttest.Texts(b))
		}
		if _, retry := byID(b, scene.IDRetry); retry != c.retry {
			t.Errorf("%s: retry %v", c.name, retry)
		}
	}
	off, _ := page(t, "offline", 960, 480, "en")
	strip, ok := byID(off, scene.IDOffline)
	if !ok || strip.Type != api.BlockText || strip.Size != api.SizeSmall || strip.Text != "Offline, as of 09:30" || !hosttest.Has(off, "2 onions") {
		t.Errorf("offline: %+v %q", strip, hosttest.Texts(off))
	}
	if _, card := find(off, func(x api.Block) bool { return x.Type == api.BlockCard }); card {
		t.Error("offline is drawn in a card")
	}
}

func TestSectionColor(t *testing.T) {
	for hex, want := range map[string]string{
		"#959595": "dim", "": "dim", "#2196f3": "sky", "#4caf50": "green", "#f44336": "rose",
		"#ff9800": "amber", "#9c27b0": "violet", "#009688": "teal", "nonsense": "dim", "#fff": "dim", "#000000": "dim",
	} {
		if got := scene.SectionColor(hex); got != want {
			t.Errorf("SectionColor(%q) = %s, want %s", hex, got, want)
		}
		if !slices.Contains(api.SectionColors, scene.SectionColor(hex)) {
			t.Errorf("%q maps outside the daemon's colors", hex)
		}
	}
}

func TestDiff(t *testing.T) {
	a, _ := page(t, "shopping", 1280, 800, "en")
	m, _ := newModel(t, 1280, 800)
	modeltest.Answer(m)
	onions, _ := m.Item(0)
	m.Toggle(model.ItemKey(onions.ID)) // 2 onions checked: it moves to Done, the header changes
	b := scene.Page(m.Snapshot("Shopping list"), "en")
	patches, ok := scene.Diff(a, b)
	if !ok {
		t.Fatal("a check needs a whole scene")
	}
	var ids []string
	for _, p := range patches {
		ids = append(ids, p.ID)
	}
	slices.Sort(ids)
	// The item moves to Done: the list it leaves and the one Done is in are patched whole (each keeps
	// its scroll), with the header and the Done count; nothing is set.
	allowed := []string{scene.IDHeader, scene.IDDoneFold, scene.IDShopA, scene.IDShopB}
	if !slices.Contains(ids, scene.IDHeader) || !slices.ContainsFunc(ids, func(id string) bool {
		return id == scene.IDShopA || id == scene.IDShopB
	}) || slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(allowed, id) }) {
		t.Errorf("patches %v", ids)
	}
	// Applying them gives the new scene.
	cur := a
	for _, p := range patches {
		var err error
		if cur, ok, err = cur.Patched(p.ID, p.Block); err != nil || !ok {
			t.Fatal(err)
		}
	}
	ja, _ := json.Marshal(cur)
	jb, _ := json.Marshal(b)
	if !bytes.Equal(ja, jb) {
		t.Error("the patched scene is not the new one")
	}
	// A view switch is a set.
	m.SetView(model.Plan)
	if _, ok := scene.Diff(b, scene.Page(m.Snapshot(""), "en")); ok {
		t.Error("a view switch was patched")
	}
	if p, ok := scene.Diff(b, b); !ok || len(p) != 0 {
		t.Error("the same scene needs patches")
	}
}

// A list too long for one scene is cut with "Show more", and stays a scene the device takes.
func TestLongListPaged(t *testing.T) {
	m, _ := newModel(t, 1280, 800)
	l := mealie.List{ListSummary: mealie.ListSummary{ID: "L1", Name: "Huge"}}
	var items []map[string]any
	for i := range 400 {
		items = append(items, map[string]any{"id": fmt.Sprintf("x%d", i), "display": fmt.Sprintf("thing number %d with a longer name", i),
			"position": i, "label": map[string]any{"id": fmt.Sprintf("l%d", i%9), "name": fmt.Sprintf("Label %d", i%9), "color": "#4caf50"}})
	}
	raw, _ := json.Marshal(map[string]any{"id": "L1", "name": "Huge", "listItems": items})
	if err := json.Unmarshal(raw, &l); err != nil {
		t.Fatal(err)
	}
	m.ShoppingDone(due(t, m, model.FetchShopping), modeltest.Lists()[:1], l, nil)
	b := scene.Page(m.Snapshot(""), "en")
	invariants(t, b)
	more := func(b api.Block) (scene.ID, bool) {
		mb, ok := find(b, func(x api.Block) bool { return strings.HasPrefix(x.ID, scene.PrefixMore) })
		if !ok {
			return scene.ID{}, false
		}
		id, ok := scene.ParseID(mb.ID)
		return id, ok && id.Kind == scene.KindMore
	}
	if _, ok := more(b); !ok {
		t.Fatal("no Show more on a list of 400")
	}
	for range 3 {
		id, ok := more(b)
		if !ok {
			t.Fatal("a page without Show more")
		}
		m.ShowMore(id.N)
		b = scene.Page(m.Snapshot(""), "en")
		invariants(t, b)
	}
	if !hosttest.Has(b, "thing number 0 ") {
		t.Error("Show more past the last page does not go back to the first")
	}
}

func TestCard(t *testing.T) {
	m, _ := newModel(t, 960, 480)
	modeltest.Answer(m) // the card's plan poll runs with the shopping list
	c, ok := scene.Card(m.Snapshot(""), "en")
	if !ok {
		t.Fatal("no card")
	}
	if err := api.ValidScene(api.OnCard, c, nil); err != nil {
		t.Fatal(err)
	}
	if !hosttest.Has(c, "Tonight: Lentil curry") || !hosttest.Has(c, "5 to buy") {
		t.Errorf("card %q", hosttest.Texts(c))
	}
}

func TestParseID(t *testing.T) {
	for id, ok := range map[string]bool{"item_0123456789ab": true, "item_" + model.ItemKey("x"): true, "item_0": false,
		"item_0123456789AB": false, "item_": false, "item_x": false, "more_0": true, "more_150": true, "more": false,
		"recipe_0123456789ab": true, "recipe_": false, "recipe_0123456789AB": false, "filter_all": true, "filter_fav": true,
		"filter_0123456789ab": true, "filter_": false, "filter_x": false, "view_recipes": true,
		"search": true, "search_close": true, "typed": false, "key_a": true, "key_space": true, "key_1": false, "key_": false, "key_ab": false,
		"view_plan": true, "view_bogus": false, "dot_3": true, "step_dots": false, "timer_2": true, "use_4": false, "ing_0": false, "servings_less": false, "servings_more": false, "servings": true, "next": true, "hdr": false,
		"plan_7": true, "plan_1234567890123456789": true, "plan_k0123456789ab": true, "plan_0": false, "plan_07": false,
		"plan_": false, "plan_k": false, "plan_k0123456789AB": false, "plan_12345678901234567890": false, "plan_-1": false} {
		if _, got := scene.ParseID(id); got != ok {
			t.Errorf("ParseID(%q) = %v", id, got)
		}
	}
}

// The page dots send change, not touch: their number is the page to go to, a whole one from 0; any other
// block's change is none of the step page's.
func TestChangeID(t *testing.T) {
	if p, ok := scene.ChangeID(scene.IDDots, 3); !ok || p.Kind != scene.KindDot || p.N != 3 {
		t.Errorf("dot 3: %+v %v", p, ok)
	}
	for _, c := range []struct {
		id string
		v  float64
	}{{scene.IDDots, -1}, {scene.IDDots, 1.5}, {scene.IDServings, 3}, {"next", 1}} {
		if _, ok := scene.ChangeID(c.id, c.v); ok {
			t.Errorf("%s %v was taken", c.id, c.v)
		}
	}
}

// An entry row as native's: a put thumbnail is an image block at the row's start (drawn at its own
// pixels, 72 units, not a button-tall row thumbnail), a cookable entry ends in "›", and a note's own
// words take one line under its name.
func TestEntryRowAsNative(t *testing.T) {
	soup := model.PlanEntry{Entry: mealie.Entry{Type: "dinner", Recipe: &mealie.RecipeSummary{Name: "Soup", Slug: "soup"}}, Thumb: "http://m/t.jpg", Key: "31"}
	r := scene.EntryRow(soup, map[string]string{"http://m/t.jpg": "t_abc"}, "en", false)
	if r.ID != "plan_31" || r.Name != "" || r.Icon != "" || r.Children[0].Type != api.BlockImage || r.Children[0].Name != "t_abc" {
		t.Errorf("a recipe with its thumbnail: %+v", r)
	}
	if last := r.Children[len(r.Children)-1]; last.Text != "›" {
		t.Errorf("a cookable entry ends in %+v", last)
	}
	if err := api.ValidScene(api.OnPage, api.List(api.Section{Items: []api.Block{r}}), nil); err != nil {
		t.Error(err)
	}
	waiting := scene.EntryRow(soup, map[string]string{}, "en", false)
	if waiting.Icon != scene.IconRecipe || waiting.Children[0].Type == api.BlockImage {
		t.Errorf("no thumbnail put yet: %+v", waiting)
	}
	note := scene.EntryRow(model.PlanEntry{Entry: mealie.Entry{Type: "dinner", Title: "Pizza night", Text: "planned via the app, a long note"}}, nil, "en", false)
	if note.ID != "" || note.Icon != scene.IconNote || hosttest.Has(note, "›") {
		t.Errorf("a note: %+v", note)
	}
	if w, ok := find(note, func(x api.Block) bool { return strings.HasPrefix(x.Text, "planned via") }); !ok || w.MaxLines != 1 {
		t.Errorf("a note's words: %+v", w)
	}
}

// TestRunningPill is native's running pill as near as the API goes: the play button turns into a
// selected chip with the stopwatch and no words, the daemon's countdown just after it held short by its
// weight; it turns into the check once the timer is done, and the play button is untouched before.
func TestRunningPill(t *testing.T) {
	idle := model.Pill{Text: "10 - 12 Min.", D: 10 * time.Minute}
	run := idle
	run.Started, run.Timer = time.Unix(1, 0), "local:1"
	done := run
	done.Done = true
	for n := 1; n <= model.Pills; n++ {
		r := scene.PillSlot(0, n, run)
		if r.ID != "pill_0" || len(r.Children) < 2 || r.Spacing != "small" {
			t.Fatalf("%d pills: running %+v", n, r)
		}
		c, bar := r.Children[0], r.Children[1]
		if c.Type != api.BlockChip || c.ID != "timer_0" || !c.Selected || c.Label != "" || c.Icon != scene.IconRunning || c.Weight != 0 {
			t.Errorf("%d pills: chip %+v", n, c)
		}
		if bar.Type != api.BlockProgress || bar.Timer != "local:1" || bar.Weight <= 0 {
			t.Errorf("%d pills: countdown %+v", n, bar)
		}
		// The countdown's share of the slot (after the chip) shrinks to a stub with one or two pills.
		rest := 0.0
		if len(r.Children) == 3 {
			rest = r.Children[2].Weight
		}
		if share := bar.Weight / (bar.Weight + rest); (n == 1 && share > 0.3) || (n == 2 && share > 0.7) {
			t.Errorf("%d pills: the countdown takes %.2f of its slot", n, share)
		}
	}
	if b := scene.PillSlot(1, 2, idle); len(b.Children) != 1 || b.Children[0].Type != api.BlockButton ||
		b.Children[0].ID != "timer_1" || b.Children[0].Icon != scene.IconPlay || b.Children[0].Label != "10 - 12 Min." {
		t.Errorf("idle %+v", b)
	}
	if b := scene.PillSlot(0, 1, done); len(b.Children) != 1 || b.Children[0].Type != api.BlockButton ||
		b.Children[0].ID != "timer_0" || b.Children[0].Icon != scene.IconDone || b.Children[0].Label != "10 - 12 Min." {
		t.Errorf("done %+v", b)
	}
}

// A step longer than a text holds is several texts, one under the other, none cut: split at a paragraph's
// end when one is in reach, else after a sentence. Only past MaxStepTexts is the last one cut.
func TestLongStepWords(t *testing.T) {
	sentence := func(i int) string { return fmt.Sprintf("Schritt %d: die Zwiebeln würfeln und glasig dünsten.", i) }
	para := func(from, n int) string {
		var s []string
		for i := range n {
			s = append(s, sentence(from+i))
		}
		return strings.Join(s, " ")
	}
	first, second := para(0, 10), para(100, 60) // about 530 and 3200 characters
	words := first + "\n\n" + second
	got := scene.StepWords(words, api.SizeBody)
	if len(got) < 4 {
		t.Fatalf("%d texts for %d characters", len(got), utf8.RuneCountInString(words))
	}
	var all []string
	for i, b := range got {
		if b.Type != api.BlockText || utf8.RuneCountInString(b.Text) > api.MaxText || strings.HasSuffix(b.Text, "…") {
			t.Errorf("text %d: %d characters, %q…", i, utf8.RuneCountInString(b.Text), b.Text[:min(len(b.Text), 40)])
		}
		if i > 0 && !strings.HasSuffix(b.Text, ".") && i < len(got)-1 {
			t.Errorf("text %d does not end after a sentence: …%q", i, b.Text[max(0, len(b.Text)-30):])
		}
		all = append(all, b.Text)
	}
	if got[0].Text != first {
		t.Errorf("the first text is not the first paragraph: %q", got[0].Text)
	}
	if strings.Join(strings.Fields(strings.Join(all, " ")), " ") != strings.Join(strings.Fields(words), " ") {
		t.Error("words were lost or changed in the split")
	}
	if err := api.ValidScene(api.OnPage, api.Column(got...), nil); err != nil {
		t.Error(err)
	}
	if short := scene.StepWords("Stir.", api.SizeBody); len(short) != 1 || short[0].Text != "Stir." {
		t.Errorf("a short step: %+v", short)
	}

	// Past MaxStepTexts the last is cut.
	huge := scene.StepWords(strings.Repeat("word ", 3000), api.SizeBody)
	if len(huge) != scene.MaxStepTexts || !strings.HasSuffix(huge[len(huge)-1].Text, "…") {
		t.Errorf("a 15000-character step: %d texts", len(huge))
	}
}

// A plan and a recipe far past anyone's stay within what the host takes: no more than api.MaxImages
// thumbnails (each one drawn counted; the rest fall back to the icon), entries and ingredient lines held
// with a "+N more" line.
func TestHugePlanAndRecipeBudget(t *testing.T) {
	images := func(b api.Block) int {
		n := 0
		var walk func(api.Block)
		walk = func(x api.Block) {
			if x.Type == api.BlockImage {
				n++
			}
			for _, c := range x.Children {
				walk(c)
			}
			for _, s := range x.Sections {
				for _, it := range s.Items {
					walk(it)
				}
			}
		}
		walk(b)
		return n
	}
	for _, sc := range screens {
		_, s := page(t, "plan", sc.w, sc.h, "en")
		s.Plan.Thumbs = map[string]string{"http://m/t.jpg": "t_abc"}
		for i := range s.Plan.Cols {
			var es []model.PlanEntry
			for j := range 20 {
				es = append(es, model.PlanEntry{Entry: mealie.Entry{Type: "dinner",
					Recipe: &mealie.RecipeSummary{Name: fmt.Sprintf("Soup %d", j), Slug: "soup"}}, Thumb: "http://m/t.jpg"})
			}
			s.Plan.Cols[i].Entries = es
		}
		b := scene.Page(s, "en")
		invariants(t, b)
		if n := images(b); n == 0 || n > api.MaxImages {
			t.Errorf("%s: %d thumbnails", sc.name, n)
		}
		if !hosttest.Has(b, "+8 more") {
			t.Errorf("%s: a day of 20 entries has no \"+8 more\": %q", sc.name, hosttest.Texts(b))
		}
		if sc.name == "portrait" && images(b) != api.MaxImages {
			t.Errorf("the agenda draws %d thumbnails, want the most a page holds", images(b))
		}
	}

	for _, sc := range screens {
		for _, name := range []string{"cook-0", "cook-2"} {
			_, s := page(t, name, sc.w, sc.h, "de")
			var ls []model.Line
			for i := range 300 {
				l := model.Line{Text: fmt.Sprintf("%d g Zutat Nummer %d, %s", i, i, strings.Repeat("fein gehackt ", 30))}
				if i%10 == 0 {
					l.Section = fmt.Sprintf("Teil %d", i/10)
				}
				ls = append(ls, l)
			}
			s.Cook.Lines, s.Cook.Sheet = ls, true
			b := scene.Page(s, "de")
			invariants(t, b)
			if !hosttest.Has(b, fmt.Sprintf("+%d weitere", 300-scene.MaxIngredientLines)) {
				t.Errorf("%s %s: 300 lines and no \"+N weitere\"", sc.name, name)
			}
		}
	}
}

// A page of plan notes with long titles and words stays within api.MaxScene: each row's name and note are
// held to MaxEntryText characters, as an ingredient line is.
func TestLongPlanNotesBudget(t *testing.T) {
	for _, sc := range screens {
		_, s := page(t, "plan", sc.w, sc.h, "de")
		for i := range s.Plan.Cols {
			var es []model.PlanEntry
			for range 12 {
				es = append(es, model.PlanEntry{Entry: mealie.Entry{Type: "dinner",
					Title: strings.Repeat("Übrig gebliebene Größe ", 50), Text: strings.Repeat("Müsli später äöü ", 60)}})
			}
			s.Plan.Cols[i].Entries = es
		}
		b := scene.Page(s, "de")
		invariants(t, b)
	}
}

// With the name bar's chips the view chips are the page's bar, the view on the page picked, and no view
// carries them in a row of its own: every view's first row is its own (the header, the recipe, the
// day cards), upright as on a landscape screen.
func TestViewChipsInTheNameBar(t *testing.T) {
	for _, c := range []struct{ name, view string }{{"shopping", "view_shopping"}, {"plan", "view_plan"}, {"recipes", "view_recipes"}, {"cook-0", "view_cooking"}} {
		for _, sc := range screens {
			b, _ := page(t, c.name, sc.w, sc.h, "en")
			if len(b.Bar) < 2 {
				t.Fatalf("%s %s: the bar is %+v", c.name, sc.name, b.Bar)
			}
			for _, chip := range b.Bar {
				if chip.Selected != (chip.ID == c.view) {
					t.Errorf("%s %s: bar chip %s selected %v", c.name, sc.name, chip.ID, chip.Selected)
				}
			}
			if _, ok := find(b, func(x api.Block) bool { return strings.HasPrefix(x.ID, scene.PrefixView) }); ok {
				t.Errorf("%s %s: a view chip is on the page as well as in the bar", c.name, sc.name)
			}
			if old, _ := oldPage(t, c.name, sc.w, sc.h, "en"); len(old.Bar) != 0 {
				t.Errorf("%s %s: a device without the bar's chips is sent a bar", c.name, sc.name)
			}
		}
	}
}

// A device without the #720 changes (v1.6.60) gets the step page's dots as a window of chips between two
// even spacers, Back, Next and Start at their own widths, the gone page's Back between even spacers, and
// the servings stepper at its default size; with them, the dots block, native's widths and the small
// stepper. Both are pages the device takes.
func TestCookByFeatures(t *testing.T) {
	for _, sc := range screens[:2] {
		old, _ := oldPage(t, "cook-2", sc.w, sc.h, "en")
		if _, ok := byID(old, scene.IDDots); ok {
			t.Errorf("%s: a v1.6.60 page has the dots block", sc.name)
		}
		foot, _ := find(old, func(x api.Block) bool {
			return x.Type == api.BlockRow && len(x.Children) > 0 && x.Children[0].ID == scene.IDBack
		})
		fk := foot.Children
		if len(fk) != 8 || fk[0].Weight != 0 || fk[len(fk)-1].ID != scene.IDNext || fk[len(fk)-1].Weight != 0 ||
			fk[1].Type != api.BlockSpacer || fk[1].Weight != fk[len(fk)-2].Weight {
			t.Errorf("%s: v1.6.60 foot %+v", sc.name, fk)
		}
		for i, d := range fk[2 : len(fk)-2] {
			if !strings.HasPrefix(d.ID, scene.PrefixDot) || d.Label != "" || d.Weight != 3.5 || d.Selected != (i == 2) {
				t.Errorf("%s: v1.6.60 dot %d %+v", sc.name, i, d)
			}
		}
		o0, _ := oldPage(t, "cook-0", sc.w, sc.h, "en")
		if n, _ := byID(o0, scene.IDNext); n.Weight != 0 {
			t.Errorf("%s: v1.6.60 Start has weight %v", sc.name, n.Weight)
		}
		if st, _ := byID(scene.Adapt(o0, scene.V1660), scene.IDServings); st.Type != api.BlockStepper || st.Size != "" {
			t.Errorf("%s: v1.6.60 servings %+v", sc.name, st)
		}
		gone, _ := oldPage(t, "cook-gone", sc.w, sc.h, "en")
		if f, _ := byID(gone, scene.IDFinish); f.Weight != 0 {
			t.Errorf("%s: v1.6.60 gone Back has weight %v", sc.name, f.Weight)
		}
		full, _ := page(t, "cook-gone", sc.w, sc.h, "en")
		if f, _ := byID(full, scene.IDFinish); f.Weight != 3 {
			t.Errorf("%s: gone Back has weight %v, want native's 3", sc.name, f.Weight)
		}
		for _, b := range []api.Block{scene.Adapt(old, scene.V1660), scene.Adapt(o0, scene.V1660), scene.Adapt(gone, scene.V1660)} {
			if err := api.ValidScene(api.OnPage, b, nil); err != nil {
				t.Errorf("%s: %v", sc.name, err)
			}
		}
	}
	// Upright: seven dots' room, still under a weight's 12.
	up, _ := page(t, "cook-2", 800, 1280, "en")
	if d, _ := byID(up, scene.IDDots); math.Abs(d.Weight-9.8) > 1e-9 {
		t.Errorf("upright dots %+v", d)
	}
}

// A recipe in a script of three bytes a character stays within api.MaxScene at every feature level: 80
// ingredient lines of 160 characters beside a step of 8000, and a recipe of a thousand section headings
// with no lines, are held to their byte budgets.
func TestWideScriptRecipeBudget(t *testing.T) {
	cjk := func(n int) string { return strings.Repeat("煮", n) }
	for _, f := range []scene.Features{scene.Legacy, scene.V1664, scene.Full} {
		for _, sc := range screens {
			for _, name := range []string{"cook-0", "cook-2"} {
				_, s := pageFor(t, name, sc.w, sc.h, "en", f)
				var ls []model.Line
				for i := range 80 {
					ls = append(ls, model.Line{Text: cjk(160), Used: i%2 == 0})
				}
				s.Cook.Lines, s.Cook.Text, s.Cook.Sheet = ls, cjk(8000), true
				b := scene.Adapt(scene.PageFor(s, "en", f), f)
				invariants(t, b)
				if !hosttest.Has(b, "more") {
					t.Errorf("%s %s: 80 wide lines and no \"+N more\"", sc.name, name)
				}

				var heads []model.Line
				for i := range 1000 {
					heads = append(heads, model.Line{Section: fmt.Sprintf("%s %d", cjk(30), i)})
				}
				heads = append(heads, model.Line{Text: "1 onion"})
				s.Cook.Lines, s.Cook.Text = heads, "Stir."
				b = scene.Adapt(scene.PageFor(s, "en", f), f)
				invariants(t, b)
				if !hosttest.Has(b, "1 onion") {
					t.Errorf("%s %s: the line after a thousand headings is lost", sc.name, name)
				}
			}
		}
	}
}

// Past MaxIngredientSections headings the list ends with "+N more": a later section's lines never show
// under an earlier heading.
func TestIngredientSectionsCapped(t *testing.T) {
	_, s := pageFor(t, "cook-0", 1280, 800, "en", scene.V1664)
	var ls []model.Line
	for i := range scene.MaxIngredientSections + 5 {
		ls = append(ls, model.Line{Section: fmt.Sprintf("Part %d", i+1), Text: fmt.Sprintf("thing %d", i+1)})
	}
	s.Cook.Lines = ls
	b := scene.IngredientList(s.Cook, "en")
	if n := len(b.Sections); n != scene.MaxIngredientSections {
		t.Errorf("%d sections, want %d", n, scene.MaxIngredientSections)
	}
	last := b.Sections[len(b.Sections)-1]
	if last.Heading != fmt.Sprintf("Part %d", scene.MaxIngredientSections) || !hosttest.Has(b, "+5 more") {
		t.Errorf("the last section is %q, texts %q", last.Heading, hosttest.Texts(b))
	}
	if hosttest.Has(b, fmt.Sprintf("thing %d", scene.MaxIngredientSections+1)) {
		t.Error("a line of a section past the cap is listed under an earlier heading")
	}
}
