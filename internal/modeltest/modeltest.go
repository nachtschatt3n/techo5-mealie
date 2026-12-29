// Package modeltest feeds a model.Model from the parity fixtures with no network, for the scene and
// model tests: every fetch the model asks for is answered from the fixtures as Mealie would answer it.
package modeltest

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/test/parity"
)

// Clock is a clock a test moves.
type Clock struct {
	mu sync.Mutex
	T  time.Time
}

// NewClock is a clock at the fixtures' day, 09:30 UTC.
func NewClock() *Clock { return &Clock{T: parity.Today} }

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.T
}

func (c *Clock) Add(d time.Duration) {
	c.mu.Lock()
	c.T = c.T.Add(d)
	c.mu.Unlock()
}

// Config is the settings a fixture model uses.
var Config = model.Config{URL: "http://mealie.test", Token: "fixture-token", KeepAwake: true, Card: true}

func decode(name string, v any) error {
	b, err := parity.Read(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// Lists is the fixtures' shopping lists.
func Lists() []mealie.ListSummary {
	var out struct {
		Items []mealie.ListSummary `json:"items"`
	}
	must(decode("lists.json", &out))
	return out.Items
}

// List is one fixture list with its items.
func List(id string) mealie.List {
	var l mealie.List
	must(decode("list-"+id+".json", &l))
	return l
}

// Entries is the fixtures' plan from one day to another, with the week's entries when asked for.
func Entries(from, to time.Time, weeks bool) []mealie.Entry {
	var out struct {
		Items []mealie.Entry `json:"items"`
	}
	must(decode("mealplans.json", &out))
	f, t := from.Format("2006-01-02"), to.Format("2006-01-02")
	var es []mealie.Entry
	for _, e := range out.Items {
		switch {
		case e.Week() && (!weeks || e.EndDate < f || e.Date > t):
		case !e.Week() && (e.Date < f || e.Date > t):
		default:
			es = append(es, e)
		}
	}
	return es
}

// ListedRecipes is the fixtures' recipe list, with the favorites marked.
func ListedRecipes() []mealie.ListedRecipe {
	var out struct {
		Items []mealie.ListedRecipe `json:"items"`
	}
	must(decode("recipes.json", &out))
	var fav struct {
		Ratings []struct {
			RecipeID string `json:"recipeId"`
		} `json:"ratings"`
	}
	must(decode("favorites.json", &fav))
	for i := range out.Items {
		for _, r := range fav.Ratings {
			out.Items[i].Favorite = out.Items[i].Favorite || r.RecipeID == out.Items[i].ID
		}
	}
	return out.Items
}

// Recipe is a fixture recipe by slug.
func Recipe(slug string) (mealie.Recipe, error) {
	var r mealie.Recipe
	if err := decode("recipe-"+slug+".json", &r); err != nil {
		return r, mealie.ErrNotFound
	}
	return r, nil
}

// Answer answers every fetch the model has due from the fixtures, until none is due, and reports how
// many it answered.
func Answer(m *model.Model) int {
	n := 0
	for range 10 {
		due := m.Due()
		if len(due) == 0 {
			return n
		}
		for _, f := range due {
			Reply(m, f, nil)
			n++
		}
	}
	return n
}

// Reply answers one fetch from the fixtures, or with err.
func Reply(m *model.Model, f model.Fetch, err error) {
	switch f.Kind {
	case model.FetchShopping:
		if err != nil {
			m.ShoppingDone(f, nil, mealie.List{}, err)
			return
		}
		lists := Lists()
		pick, _ := model.ChooseList(lists, f.Pick)
		m.ShoppingDone(f, lists, List(pick.ID), nil)
	case model.FetchPlan:
		if err != nil {
			m.PlanDone(f, nil, err)
			return
		}
		m.PlanDone(f, Entries(f.From, f.To, true), nil)
	case model.FetchRecipes:
		if err != nil {
			m.RecipesDone(f, nil, err)
			return
		}
		m.RecipesDone(f, ListedRecipes(), nil)
	case model.FetchRecipe:
		if err != nil {
			m.RecipeDone(f, mealie.Recipe{}, err)
			return
		}
		r, rerr := Recipe(f.Slug)
		m.RecipeDone(f, r, rerr)
	}
}

func must(err error) {
	if err != nil {
		panic(fmt.Sprint("modeltest: ", err))
	}
}
