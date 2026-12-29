package model

import (
	"slices"
	"strings"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
)

// The Recipes view: every recipe in Mealie by name, narrowed to a category or to the favorites.

const (
	RecipesEvery = 10 * time.Minute
	// RecipesCap is how many recipes one page of the list shows: under the 32 pictures a scene may have.
	RecipesCap = 24
)

// The filters that are not a category's.
const (
	FilterAll       = "all"
	FilterFavorites = "fav"
)

// RecipeFilter is one line of the filter column: Key is FilterAll, FilterFavorites, or ItemKey of the
// category's slug; Name the category's, "" for the other two.
type RecipeFilter struct {
	Key      string
	Name     string
	Count    int
	Selected bool
}

// RecipeRow is one recipe of the list: Key names its row (recipe_<Key>, ItemKey of its id), Thumb is the
// address of its thumbnail, "" for none.
type RecipeRow struct {
	Key     string
	Slug    string
	Name    string
	Seconds int
	Thumb   string
}

type recipesState struct {
	feed    Feed
	all     []mealie.ListedRecipe
	filters []RecipeFilter
	filter  string // a RecipeFilter's Key; "" is FilterAll
	offset  int
	// searching is the letter keys in place of the filters, query what is typed.
	searching bool
	query     string
}

// RecipesDone is the recipe list read, or why it was not.
func (m *Model) RecipesDone(f Fetch, rs []mealie.ListedRecipe, err error) {
	if f.Gen != m.gen {
		return
	}
	s := &m.recipes
	s.feed.done(m.now(), err, RecipesEvery)
	if err != nil {
		return
	}
	s.all = rs
	s.filters = recipeFilters(rs)
	if !slices.ContainsFunc(s.filters, func(x RecipeFilter) bool { return x.Key == s.filter }) {
		s.filter, s.offset = "", 0 // the category is gone
	}
	if s.offset >= len(s.matching()) {
		s.offset = 0
	}
}

// recipeFilters is all of them, the favorites when there are any, then the categories in use, by name.
func recipeFilters(rs []mealie.ListedRecipe) []RecipeFilter {
	favorites := 0
	count := map[string]int{}
	name := map[string]string{}
	for _, r := range rs {
		if r.Favorite {
			favorites++
		}
		for _, c := range r.Categories {
			if trim(c.Name) != "" && c.Slug != "" {
				count[c.Slug]++
				name[c.Slug] = trim(c.Name)
			}
		}
	}
	out := []RecipeFilter{{Key: FilterAll, Count: len(rs)}}
	if favorites > 0 {
		out = append(out, RecipeFilter{Key: FilterFavorites, Count: favorites})
	}
	var cats []RecipeFilter
	for slug, n := range count {
		cats = append(cats, RecipeFilter{Key: ItemKey(slug), Name: name[slug], Count: n})
	}
	slices.SortFunc(cats, func(a, b RecipeFilter) int {
		if d := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); d != 0 {
			return d
		}
		return strings.Compare(a.Key, b.Key)
	})
	return append(out, cats...)
}

// matching is the recipes the search finds, or the filter lets through, in Mealie's order.
func (s *recipesState) matching() []mealie.ListedRecipe {
	if s.searching {
		return find(s.all, s.query)
	}
	if s.filter == "" || s.filter == FilterAll {
		return s.all
	}
	var out []mealie.ListedRecipe
	for _, r := range s.all {
		if s.filter == FilterFavorites {
			if r.Favorite {
				out = append(out, r)
			}
			continue
		}
		if slices.ContainsFunc(r.Categories, func(c mealie.Category) bool { return ItemKey(c.Slug) == s.filter }) {
			out = append(out, r)
		}
	}
	return out
}

// FilterRecipes narrows the list to the filter with the key; one the list does not have is ignored.
func (m *Model) FilterRecipes(key string) {
	s := &m.recipes
	if slices.ContainsFunc(s.filters, func(x RecipeFilter) bool { return x.Key == key }) {
		s.filter, s.offset = key, 0
	}
	m.Touched()
}

// RecipeByKey is the listed recipe whose ItemKey is key, and whether there is one.
func (m *Model) RecipeByKey(key string) (mealie.ListedRecipe, bool) {
	for _, r := range m.recipes.all {
		if ItemKey(r.ID) == key {
			return r, true
		}
	}
	return mealie.ListedRecipe{}, false
}

// recipesSnap is the Recipes view's data: the filters, and the page of the list from the offset.
func (m *Model) recipesSnap() RecipesSnap {
	s := &m.recipes
	out := RecipesSnap{FeedSnap: feedSnap(s.feed), Offset: s.offset, Thumbs: map[string]string{},
		Empty: len(s.all) == 0, Searching: s.searching, Query: s.query}
	for _, f := range s.filters {
		f.Selected = f.Key == s.filter || (s.filter == "" && f.Key == FilterAll)
		if f.Selected {
			out.Filter = f.Key
		}
		out.Filters = append(out.Filters, f)
	}
	rs := s.matching()
	out.Total = len(rs)
	c := m.cfg.Client()
	for _, r := range rs[min(s.offset, len(rs)):min(s.offset+RecipesCap, len(rs))] {
		row := RecipeRow{Key: ItemKey(r.ID), Slug: r.Slug, Name: r.Name, Seconds: r.TotalTimeSeconds,
			Thumb: c.ImageURL(r.ID, r.Image, mealie.Tiny)}
		if name, ok := m.thumbs()[row.Thumb]; ok && row.Thumb != "" {
			out.Thumbs[row.Thumb] = name
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

// PicturesWanted is the addresses of the thumbnails the view on the page draws, in its order: the plan's
// (ThumbsWanted), or those of the recipes on this page of the list.
func (m *Model) PicturesWanted() []string {
	var out []string
	switch m.view {
	case Plan:
		for _, e := range m.ThumbsWanted() {
			out = append(out, e.Thumb)
		}
	case Recipes:
		for _, r := range m.recipesSnap().Rows {
			if r.Thumb != "" {
				out = append(out, r.Thumb)
			}
		}
	}
	return out
}
