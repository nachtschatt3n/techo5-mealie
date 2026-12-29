package model

import (
	"slices"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/layout"
	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
)

// Snapshot is the model as a scene draws it: values only, built fresh, so a scene builder reads nothing
// that changes under it, and has no clock but Now.
type Snapshot struct {
	Now    time.Time
	Layout layout.L
	// Hour12 is whether times of day are said on a 12-hour clock ("12:42 AM") rather than "00:42".
	Hour12 bool
	// Configured is whether Mealie is set up; BadAddress an address that did not parse.
	Configured bool
	BadAddress bool
	View       View
	// CookShown is whether the Cooking chip shows: a recipe is open.
	CookShown bool
	Shop      ShopSnap
	Plan      PlanSnap
	Recipes   RecipesSnap
	Cook      CookSnap
	// Tonight is the name of today's recipe to cook, for the card over the clock; "" for none.
	Tonight string
}

// FeedSnap is a feed's state.
type FeedSnap struct {
	Loaded  bool
	Fetched time.Time
	Err     error
}

func feedSnap(f Feed) FeedSnap { return FeedSnap{Loaded: f.Loaded, Fetched: f.Fetched, Err: f.Err} }

// ShopItem is one item as the page shows it: Key names its row (item_<Key>, ItemKey of its id).
type ShopItem struct {
	Key     string
	ID      string
	Text    string
	Checked bool
}

// ShopGroup is the unchecked items of one label; Label "" for the items without one. Color is the
// label's hex.
type ShopGroup struct {
	Label string
	Color string
	Items []ShopItem
}

// ShopSnap is the Shopping view's data.
type ShopSnap struct {
	FeedSnap
	ListName string
	Lists    int
	Groups   []ShopGroup
	Done     []ShopItem
	ToBuy    int
	Empty    bool // the list has no items at all
	DoneOpen bool
	Undo     bool
	Failed   bool // "Couldn't save, try again" shows
	// Offset and Cap are the items drawn, for a list too long for one scene: from Offset, at most Cap
	// of them (fewer when they would not fit the scene's 64 KB; the scene decides).
	Offset, Cap int
}

// PlanSnap is the Plan view's data.
type PlanSnap struct {
	FeedSnap
	Cols   []PlanCol
	Window int
	Empty  bool
	// Thumbs are the thumbnails put, by their address: the image's name.
	Thumbs map[string]string
}

// RecipesSnap is the Recipes view's data, while that view is on the page.
type RecipesSnap struct {
	FeedSnap
	Filters []RecipeFilter
	Filter  string // the chosen one's Key
	Empty   bool   // Mealie has no recipes at all
	// Searching is the letter keys on the page in place of the filters, Query what is typed.
	Searching bool
	Query     string
	// Rows are the recipes on this page of the list, from Offset; Total is how many the filter lets through.
	Rows          []RecipeRow
	Offset, Total int
	// Thumbs are the thumbnails put, by their address: the image's name.
	Thumbs map[string]string
}

// CookSnap is the Cooking view's data.
type CookSnap struct {
	FeedSnap
	Slug      string
	Gone      bool
	Ready     bool // the recipe has been read
	Name      string
	Desc      string
	Step      int
	Steps     int
	Text      string
	Summary   string
	HasBase   bool
	Servings  float64
	Value     float64
	Min, Max  float64
	StepBy    float64
	Scale     float64
	NotScaled bool
	Lines     []Line
	Pills     []Pill
	Sheet     bool
	Photo     string
}

// Snapshot is the model now. fallbackList is what an unnamed list is called.
func (m *Model) Snapshot(fallbackList string) Snapshot {
	s := Snapshot{
		Now: m.now(), Layout: m.Layout, Hour12: m.Hour12, Configured: m.cfg.Set(), BadAddress: m.cfg.BadAddress,
		View: m.view, CookShown: m.cookAlive(),
	}
	// Shopping: grouped by the checks as the page shows them (buildShop over shopItemsOf): an item being
	// written is where its new check puts it at once, a checked one in Done, an unchecked one back in
	// its label. Undo hides while the failure note shows (canUndo && !failing).
	sh := &m.shop
	failed := !sh.noteUntil.IsZero() && s.Now.Before(sh.noteUntil)
	s.Shop = ShopSnap{FeedSnap: feedSnap(sh.feed), ListName: m.ListName(fallbackList), Lists: len(sh.lists),
		DoneOpen: sh.doneOpen, Offset: sh.offset, Cap: ShopCap,
		Undo:   sh.undoID != "" && s.Now.Before(sh.undoUntil) && !failed,
		Failed: failed}
	item := func(it mealie.Item) ShopItem {
		return ShopItem{Key: ItemKey(it.ID), ID: it.ID, Text: it.Text(), Checked: it.Checked}
	}
	over := sh.list
	over.Items = slices.Clone(sh.list.Items)
	for i := range over.Items {
		over.Items[i].Checked = m.Checked(over.Items[i])
	}
	groups, done := over.Group()
	shown := 0
	for _, g := range groups {
		sg := ShopGroup{}
		if g.Label != nil {
			sg.Label, sg.Color = g.Label.Name, g.Label.HexColor()
			if sg.Label == "" {
				sg.Label = " "
			}
		}
		for _, it := range g.Items {
			if it.Text() == "" {
				continue
			}
			si := item(it)
			if !si.Checked {
				s.Shop.ToBuy++
			}
			sg.Items = append(sg.Items, si)
			shown++
		}
		if len(sg.Items) > 0 {
			s.Shop.Groups = append(s.Shop.Groups, sg)
		}
	}
	for _, it := range done {
		if it.Text() == "" {
			continue
		}
		si := item(it)
		if !si.Checked {
			s.Shop.ToBuy++
		}
		s.Shop.Done = append(s.Shop.Done, si)
		shown++
	}
	s.Shop.Empty = sh.feed.Loaded && shown == 0

	// Plan.
	s.Plan = PlanSnap{FeedSnap: feedSnap(m.plan.feed), Cols: m.PlanCols(), Window: m.plan.window,
		Empty: m.plan.data.Empty(), Thumbs: map[string]string{}}
	for k, v := range m.thumbs() {
		s.Plan.Thumbs[k] = v
	}

	if m.view == Recipes {
		s.Recipes = m.recipesSnap()
	}

	if e, ok := m.TonightFromPlan(); ok {
		s.Tonight = e.Name()
	}

	// Cooking.
	k := &m.cook
	s.Cook = CookSnap{FeedSnap: feedSnap(k.feed), Slug: k.slug, Gone: k.gone, Photo: k.photo}
	if c := k.c; c != nil {
		s.Cook.Ready = true
		s.Cook.Name = c.Recipe.Name
		s.Cook.Desc = mealie.Plain(c.Recipe.Description)
		s.Cook.Step, s.Cook.Steps = c.Step(), c.Steps()
		s.Cook.Text, s.Cook.Summary = c.Text(), c.Summary()
		s.Cook.Servings, s.Cook.HasBase = c.Servings()
		s.Cook.Value, s.Cook.Min, s.Cook.Max, s.Cook.StepBy = c.Bounds()
		s.Cook.Scale = c.Scale()
		s.Cook.NotScaled = c.NotScaled()
		s.Cook.Lines = c.Lines()
		s.Cook.Pills = c.Pills()
		s.Cook.Sheet = c.sheet
	}
	return s
}

// thumbs is the thumbnails put, by address.
func (m *Model) thumbs() map[string]string {
	if m.thumbMap == nil {
		m.thumbMap = map[string]string{}
	}
	return m.thumbMap
}

// SetThumb records a thumbnail put under name for the address; "" lets it go.
func (m *Model) SetThumb(url, name string) {
	if name == "" {
		delete(m.thumbs(), url)
		return
	}
	m.thumbs()[url] = name
}

// Thumbs is the thumbnails put, by address.
func (m *Model) Thumbs() map[string]string { return m.thumbs() }
