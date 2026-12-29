package scene

import (
	"strconv"
	"strings"

	"github.com/nachtschatt3n/techo5-mealie/internal/model"
)

// Block ids. The daemon's ids are names (lowercase letters, digits and underscores, starting with a
// letter, at most 32 characters: addonapi.ValidName), so a Mealie id (a 36-character UUID) cannot be
// one: an item is item_<key>, key 12 hex digits of a hash of its Mealie id (model.ItemKey), which stays
// the item's whatever a fetch does to the list. A plan entry is plan_<key>, key its Mealie id (a number)
// or "k" and 12 hex digits for one with none (model.PlanEntry's Key), for the same reason. The lists of the Shopping view are shop_a and shop_b, so
// a check that moves an item to Done patches the list (its scroll kept) instead of setting the page.
const (
	IDHeader   = "hdr"
	IDUndo     = "undo"
	IDRetry    = "retry"
	IDListNext = "list_next"
	IDDoneFold = "done_fold"
	IDShopA    = "shop_a"
	IDShopB    = "shop_b"
	IDServings = "servings"
	IDNext     = "next"
	IDBack     = "back"
	IDFinish   = "finish"
	IDSheet    = "sheet"
	// IDIngredients is the cooking ingredient list's: never a tap (its rows have none), it lets a servings
	// change go as one scene.patch of the list, so the page's scrolls stay where they are.
	IDIngredients = "ingredients"
	IDOffline     = "offline"
	IDPills       = "pills"
	// IDDots is the step page's page dots, whose change event is a page to go to.
	IDDots = "step_dots"
	// IDFilters is the Recipes view's filter column.
	IDFilters = "filters"
	// IDSearch opens the recipe search, IDSearchClose leaves it, IDTyped is what is typed.
	IDSearch      = "search"
	IDSearchClose = "search_close"
	IDTyped       = "typed"

	PrefixView = "view_"
	PrefixItem = "item_"
	PrefixMore = "more_"
	PrefixPlan = "plan_"
	// PrefixRecipe is a row of the recipe list: recipe_<key>, model.ItemKey of the recipe's id.
	// PrefixFilter is a chip of its filter column: a model.RecipeFilter's Key.
	PrefixRecipe = "recipe_"
	PrefixFilter = "filter_"
	// PrefixKey is a key of the search: a letter, or model.KeySpace, KeyDelete or KeyClear.
	PrefixKey   = "key_"
	PrefixDot   = "dot_" // chip page dots, on a device without the dots block
	PrefixTimer = "timer_"
	PrefixPill  = "pill_"
)

// Kind is what a tappable id does.
type Kind int

const (
	KindNone Kind = iota
	KindView
	KindRetry
	KindListNext
	KindUndo
	KindDoneFold
	KindMore
	KindItem
	KindPlan
	KindRecipe
	KindFilter
	KindSearch
	KindSearchClose
	KindKey
	KindServings
	KindNext
	KindBack
	KindFinish
	KindDot
	KindSheet
	KindTimer
)

// ID is a tappable id read back: its kind, and its number, item or plan entry key, or view. KindServings
// is the servings stepper's, which sends change, never touch.
type ID struct {
	Kind Kind
	N    int
	Key  string
	View string
}

// ItemKeyLen is how many hex digits an item's key has.
const ItemKeyLen = 12

// ItemID is the row id of the item with the key.
func ItemID(key string) string { return PrefixItem + key }

// PlanID is the row id of the plan entry with the key.
func PlanID(key string) string { return PrefixPlan + key }

// planKey is whether s is a plan entry's key: a Mealie id (digits, no leading zero, at most 19, so the id
// is within a name's 32 characters), or "k" and ItemKeyLen hex digits.
func planKey(s string) bool {
	if k, ok := strings.CutPrefix(s, "k"); ok {
		return hexKey(k)
	}
	if s == "" || len(s) > 19 || s[0] == '0' {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func hexKey(s string) bool {
	if len(s) != ItemKeyLen {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ParseID reads an id a touch event names. ok is false for one the page never makes tappable. The dots
// block (IDDots) sends change, not touch, and is read by ChangeID; chip page dots (PrefixDot, a device
// without it) are touched.
func ParseID(id string) (ID, bool) {
	switch id {
	case IDRetry:
		return ID{Kind: KindRetry}, true
	case IDListNext:
		return ID{Kind: KindListNext}, true
	case IDUndo:
		return ID{Kind: KindUndo}, true
	case IDDoneFold:
		return ID{Kind: KindDoneFold}, true
	case IDServings:
		return ID{Kind: KindServings}, true
	case IDNext:
		return ID{Kind: KindNext}, true
	case IDBack:
		return ID{Kind: KindBack}, true
	case IDFinish:
		return ID{Kind: KindFinish}, true
	case IDSearch:
		return ID{Kind: KindSearch}, true
	case IDSearchClose:
		return ID{Kind: KindSearchClose}, true
	case IDSheet:
		return ID{Kind: KindSheet}, true
	}
	if k, ok := strings.CutPrefix(id, PrefixItem); ok {
		if !hexKey(k) {
			return ID{}, false
		}
		return ID{Kind: KindItem, Key: k}, true
	}
	if k, ok := strings.CutPrefix(id, PrefixPlan); ok {
		if !planKey(k) {
			return ID{}, false
		}
		return ID{Kind: KindPlan, Key: k}, true
	}
	if k, ok := strings.CutPrefix(id, PrefixRecipe); ok {
		if !hexKey(k) {
			return ID{}, false
		}
		return ID{Kind: KindRecipe, Key: k}, true
	}
	if k, ok := strings.CutPrefix(id, PrefixFilter); ok {
		if k != model.FilterAll && k != model.FilterFavorites && !hexKey(k) {
			return ID{}, false
		}
		return ID{Kind: KindFilter, Key: k}, true
	}
	if k, ok := strings.CutPrefix(id, PrefixKey); ok {
		switch {
		case k == model.KeySpace, k == model.KeyDelete, k == model.KeyClear, len(k) == 1 && k[0] >= 'a' && k[0] <= 'z':
			return ID{Kind: KindKey, Key: k}, true
		}
		return ID{}, false
	}
	if v, ok := strings.CutPrefix(id, PrefixView); ok {
		switch v {
		case "shopping", "plan", "recipes", "cooking":
			return ID{Kind: KindView, View: v}, true
		}
		return ID{}, false
	}
	for _, p := range []struct {
		prefix string
		kind   Kind
	}{{PrefixMore, KindMore}, {PrefixDot, KindDot}, {PrefixTimer, KindTimer}} {
		if rest, ok := strings.CutPrefix(id, p.prefix); ok {
			n, err := strconv.Atoi(rest)
			if err != nil || n < 0 || strconv.Itoa(n) != rest {
				return ID{}, false
			}
			return ID{Kind: p.kind, N: n}, true
		}
	}
	return ID{}, false
}

func numbered(prefix string, n int) string { return prefix + strconv.Itoa(n) }

// ChangeID reads a change event: the page dots' (IDDots) number is the page to go to, KindDot. ok is false
// for any other block, or a value that is not a page's number.
func ChangeID(id string, value float64) (ID, bool) {
	if id != IDDots || value < 0 || value != float64(int(value)) {
		return ID{}, false
	}
	return ID{Kind: KindDot, N: int(value)}, true
}
