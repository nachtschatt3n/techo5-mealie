package app

import (
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
)

// Browsing: the tab, every recipe's picture though more than ThumbsAtOnce, a category, a recipe opened by
// a tap, and the way back to the list as it was left.
func TestBrowseRecipes(t *testing.T) {
	r := newRig(t, rigOpt{version: "v1.6.65"})
	r.shown(true)
	if n := r.fake.Count("GET", "/api/recipes"); n != 0 {
		t.Errorf("the recipes were read %d times before their view was opened", n)
	}
	r.touch("view_recipes")
	pictures := func() (n int) {
		p, _ := r.rec.Page()
		var walk func(api.Block)
		walk = func(b api.Block) {
			if b.Type == api.BlockImage {
				n++
			}
			for _, c := range b.Children {
				walk(c)
			}
			for _, s := range b.Sections {
				for _, it := range s.Items {
					walk(it)
				}
			}
		}
		walk(p)
		return n
	}
	// All but the tomato soup, which has no picture.
	if n := pictures(); n != 13 {
		t.Errorf("%d pictures, want 13", n)
	}
	dinner := scene.PrefixFilter + model.ItemKey("dinner")
	r.touch(dinner)
	if n := pictures(); n != 5 {
		t.Errorf("%d pictures in Dinner, want 5", n)
	}
	curry := scene.PrefixRecipe + model.ItemKey("id-lentil-curry")
	r.touch(curry)
	if c := r.a.m.Open(); r.a.m.View() != model.Cooking || c == nil || c.Recipe.Slug != "lentil-curry" {
		t.Fatalf("the tap did not open the curry: %s", r.a.m.View())
	}
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventBack})
	r.drain()
	if s := r.a.m.Snapshot(""); s.View != model.Recipes || s.Recipes.Total != 5 {
		t.Errorf("back went to %s with %d recipes, want Dinner's 5", s.View, s.Recipes.Total)
	}
	r.touch(curry)
	for range 4 {
		r.touch("next")
	}
	if v := r.a.m.View(); v != model.Recipes {
		t.Errorf("Finish went to %s, want recipes", v)
	}
	// Opened from the plan, back is the plan again.
	r.touch("view_plan")
	r.touch("plan_3")
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventBack})
	if v := r.a.m.View(); v != model.Plan {
		t.Errorf("back went to %s, want plan", v)
	}
	if n := len(r.rec.Images()); n > model.ThumbsHeld+1 {
		t.Errorf("%d images held on the plan", n)
	}
	r.touch("view_recipes")
	r.touch("search")
	for _, k := range []string{"key_c", "key_u", "key_r"} {
		r.touch(k)
	}
	if n := pictures(); n != 1 {
		t.Errorf("%d recipes found for cur, want the curry", n)
	}
	r.touch(curry)
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventBack})
	r.drain()
	if s := r.a.m.Snapshot("").Recipes; s.Query != "cur" || s.Total != 1 {
		t.Errorf("back went to the search %q with %d", s.Query, s.Total)
	}
	r.touch("search_close")
	if s := r.a.m.Snapshot("").Recipes; s.Searching || s.Total != 14 {
		t.Errorf("closed: searching %v, %d recipes", s.Searching, s.Total)
	}
	if c := r.cmd("show", `{"page":"recipes","recipe":"Soup"}`); !c.OK || r.a.m.Snapshot("").Recipes.Total != 2 {
		t.Errorf("show recipes with words: %+v", c)
	}
	if c := r.cmd("show", `{"page":"recipes"}`); !c.OK || r.a.m.View() != model.Recipes {
		t.Errorf("show recipes: %+v, on %s", c, r.a.m.View())
	}
}
