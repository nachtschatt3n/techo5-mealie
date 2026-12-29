package scene

import (
	"strconv"
	"strings"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/text"
)

// MaxFilters is the most lines of the filter column: with the recipes of a page (model.RecipesCap) they
// stay well within the host's api.MaxBlocks and api.MaxScene.
const MaxFilters = 60

// Recipes is the Recipes view's body: at the start a narrow column of the search and the filters (all, the
// favorites, each category), and beside it the recipes the chosen one lets through, each a tap from being
// opened; the two scroll on their own. While searching, the letter keys are in the column's place, and the
// recipes are those found so far; upright, where the width is short, the keys are under them.
func Recipes(s model.Snapshot, lang string, chips []api.Block) []api.Block {
	r := s.Recipes
	if st, ok := feedState(r.FeedSnap, lang); ok {
		return append(top(chips), st...)
	}
	out := append(top(chips), Offline(r.FeedSnap, s, lang)...)
	if r.Empty {
		return append(out, State(IconRecipe, text.T(lang, "addon_no_recipes"), false, lang)...)
	}
	var rows []api.Block
	for _, x := range r.Rows {
		rows = append(rows, RecipeRow(x, r.Thumbs, lang))
	}
	switch next := r.Offset + len(r.Rows); {
	case r.Total == 0:
		rows = append(rows, lines(Text(text.T(lang, "addon_none_found"), api.SizeBody), 2))
	case next < r.Total:
		rows = append(rows, moreRow("addon_show_more", next, lang))
	case r.Offset > 0:
		rows = append(rows, moreRow("addon_show_first", 0, lang))
	}
	recipes := withID(list(api.Section{Items: rows}), recipesListID(r))
	if r.Searching {
		keys := Keys(r, lang)
		if !s.Layout.Landscape() {
			return append(out, withWeight(recipes, 1), keys)
		}
		return append(out, withWeight(api.Row(withWeight(keys, 1), withWeight(recipes, 1)), 1))
	}
	fs := []api.Block{api.Chip(IDSearch, text.T(lang, "addon_search"), IconSearch)}
	for i, f := range r.Filters {
		if i == MaxFilters {
			break
		}
		fs = append(fs, FilterChip(f, lang))
	}
	filters := withID(list(api.Section{Items: fs}), IDFilters)
	return append(out, withWeight(api.Row(withWeight(filters, 1), withWeight(recipes, 2)), 1))
}

// recipesListID is the id of the recipe list for what it lists, the filter or the search, and its offset:
// something else listed is another list, which starts at its top, while a picture that arrives is patched
// into the list on the screen.
func recipesListID(r model.RecipesSnap) string {
	what := r.Filter
	if r.Searching {
		what = "s" + model.ItemKey(r.Query)
	}
	return "list_" + what + "_" + strconv.Itoa(r.Offset)
}

// keyColumns is how many keys a row of the search's has: in half a landscape screen's width each is as
// wide as a finger on the smallest screen, which a typewriter's ten would not be.
const keyColumns = 6

// Keys is the search's keys: what is typed, with the way out beside it, the letters in their order, and
// space, delete and clear. A device has no keyboard an add-on may ask for. There are no digits: a scene
// may not have a pad of them.
func Keys(r model.RecipesSnap, lang string) api.Block {
	typed := lines(Text(text.T(lang, "addon_type"), api.SizeSmall), 1)
	if r.Query != "" {
		typed = lines(bold(Text(r.Query+"_", api.SizeBody)), 1)
	}
	kids := []api.Block{api.Row(withWeight(withID(typed, IDTyped), 1), api.Chip(IDSearchClose, text.T(lang, "addon_close"), ""))}
	var row []api.Block
	for c := 'a'; c <= 'z'; c++ {
		row = append(row, key(string(c), strings.ToUpper(string(c)), 1))
		if len(row) == keyColumns {
			kids = append(kids, keyRow(row))
			row = nil
		}
	}
	// The last letters' row is filled by the space, two keys wide, and delete and clear.
	row = append(row, key(model.KeySpace, text.T(lang, "addon_space"), 2),
		iconKey(model.KeyDelete, IconDelete), iconKey(model.KeyClear, IconClear))
	kids = append(kids, keyRow(row))
	c := api.Column(kids...)
	c.Spacing = "small"
	return c
}

func key(name, label string, w float64) api.Block {
	return withWeight(api.Chip(PrefixKey+name, label, ""), w)
}

func iconKey(name, icon string) api.Block { return withWeight(api.Chip(PrefixKey+name, "", icon), 1) }

func keyRow(keys []api.Block) api.Block {
	r := api.Row(keys...)
	r.Spacing = "small"
	return r
}

func moreRow(key string, next int, lang string) api.Block {
	b := api.Row(Text(text.T(lang, key), api.SizeBody))
	b.ID, b.Icon = numbered(PrefixMore, next), IconMore
	return b
}

// FilterChip is one filter: its name and how many recipes it has, selected when it is the one chosen.
func FilterChip(f model.RecipeFilter, lang string) api.Block {
	name := f.Name
	switch f.Key {
	case model.FilterAll:
		name = text.T(lang, "addon_all_recipes")
	case model.FilterFavorites:
		name = text.T(lang, "addon_favorites")
	}
	count := sprintf(" (%d)", f.Count)
	c := api.Chip(PrefixFilter+f.Key, cut(text.Clean(name, false), api.MaxBlockLabel-len(count))+count, "")
	c.Selected = f.Selected
	return c
}

// RecipeRow is one recipe, as a plan entry's row (EntryRow): its picture at the start, its icon until that
// is put, its name on up to two lines with how long it takes under it. Every row opens a
// recipe, so none says so with a "›", which the list's scroll bar would be drawn over.
func RecipeRow(x model.RecipeRow, thumbs map[string]string, lang string) api.Block {
	col := []api.Block{lines(Text(cut(x.Name, MaxEntryText), api.SizeBody), 2)}
	if d := text.Duration(x.Seconds, lang); d != "" {
		col = append(col, lines(Text(d, api.SizeSmall), 1))
	}
	c := api.Column(col...)
	c.Spacing = "none"
	r := api.Row(withWeight(c, 1))
	r.ID = PrefixRecipe + x.Key
	if name, ok := thumbs[x.Thumb]; ok && x.Thumb != "" {
		r.Children = append([]api.Block{api.ImageNamed(name)}, r.Children...)
	} else {
		r.Icon = IconRecipe
	}
	return r
}
