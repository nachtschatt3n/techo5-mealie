package scene_test

import (
	"fmt"
	"strings"
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/hosttest"
	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/modeltest"
	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
)

func TestRecipesContent(t *testing.T) {
	b, _ := page(t, "recipes", 1280, 800, "en")
	ls := lists(b)
	if len(ls) != 2 || ls[0].ID != scene.IDFilters {
		t.Fatalf("%d lists, want the filters and the recipes", len(ls))
	}
	got := strings.Join(sectionTexts(ls[0].Sections[0]), " ")
	if want := "All (14) Favorites (2) Baking (3) Breakfast (3) Dinner (5) Salads (1) Soups (2)"; got != "Search "+want {
		t.Errorf("filters %q, want %q", got, want)
	}
	rows := ls[1].Sections[0].Items
	if len(rows) != 14 || !hosttest.Has(rows[0], "Apple cake") || !hosttest.Has(rows[1], "1 h 10 min") {
		t.Errorf("%d recipes, the first %v", len(rows), hosttest.Texts(rows[0]))
	}
	cat, _ := page(t, "recipes-category", 1280, 800, "en")
	cl := lists(cat)
	if n := len(cl[1].Sections[0].Items); n != 5 {
		t.Errorf("%d recipes in Dinner, want 5", n)
	}
	if cl[1].ID == ls[1].ID {
		t.Error("another filter's list has the same id: it would keep the first one's scroll")
	}
	if e, _ := page(t, "recipes-empty", 1280, 800, "de"); !hosttest.Has(e, "Keine Rezepte in Mealie") {
		t.Error("an empty Mealie does not say so")
	}
}

// A long collection is shown a page at a time, every recipe on one page, each page one the device takes
// with all its pictures put.
func TestRecipesPaged(t *testing.T) {
	m, _ := newModel(t, 960, 480)
	m.SetShown(true)
	m.SetView(model.Recipes)
	var rs []mealie.ListedRecipe
	for i := range 60 {
		cat := fmt.Sprintf("Category %d", i)
		rs = append(rs, mealie.ListedRecipe{ID: fmt.Sprint("id", i), Slug: fmt.Sprint("s", i), Image: "k",
			Name: strings.Repeat("語", 300), TotalTimeSeconds: 3600, Categories: []mealie.Category{{Name: strings.Repeat(cat, 20), Slug: cat}}})
	}
	m.RecipesDone(due(t, m, model.FetchRecipes), rs, nil)
	seen := map[string]bool{}
	for _, want := range []int{24, 24, 12} {
		for i, url := range m.PicturesWanted() {
			m.SetThumb(url, fmt.Sprintf("t_%d", i))
		}
		b := scene.PageFor(m.Snapshot(""), "en", scene.Full)
		invariants(t, b)
		n, next := 0, -1
		for _, it := range lists(b)[1].Sections[0].Items {
			p, ok := scene.ParseID(it.ID)
			switch {
			case ok && p.Kind == scene.KindRecipe:
				if seen[p.Key] || it.Children[0].Type != api.BlockImage {
					t.Errorf("recipe %s twice, or without its picture", p.Key)
				}
				seen[p.Key] = true
				n++
			case ok && p.Kind == scene.KindMore:
				next = p.N
			}
		}
		if n != want || next < 0 {
			t.Fatalf("%d recipes and next %d, want %d", n, next, want)
		}
		m.ShowMore(next)
	}
	if s := m.Snapshot(""); len(seen) != 60 || s.Recipes.Offset != 0 {
		t.Errorf("%d recipes seen, back at %d", len(seen), s.Recipes.Offset)
	}
	// A category that is gone after a fetch leaves all the recipes, not an empty list.
	m.FilterRecipes(model.ItemKey("Category 59"))
	m.Retry()
	m.RecipesDone(due(t, m, model.FetchRecipes), rs[:5], nil)
	if s := m.Snapshot(""); s.Recipes.Total != 5 || s.Recipes.Filter != model.FilterAll {
		t.Errorf("after the category went: %d of filter %q", s.Recipes.Total, s.Recipes.Filter)
	}
}

func TestRecipesOnlyReadWhileShown(t *testing.T) {
	m, clk := newModel(t, 960, 480)
	count := func() (n int) {
		for _, f := range m.Due() {
			if f.Kind == model.FetchRecipes {
				n++
			}
			modeltest.Reply(m, f, nil)
		}
		return n
	}
	m.SetShown(false)
	m.SetView(model.Recipes)
	if count() != 0 {
		t.Error("read with the page away")
	}
	m.SetShown(true)
	if count() != 1 || count() != 0 {
		t.Error("not read once when shown")
	}
	clk.Add(model.RecipesEvery)
	if count() != 1 {
		t.Error("not read again after RecipesEvery")
	}
}
