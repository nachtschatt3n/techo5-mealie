package mealie

import (
	"context"
	"net/url"
	"strconv"
)

// Category is one of a recipe's categories.
type Category struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// ListedRecipe is what the recipe list says of a recipe, as far as browsing needs it.
type ListedRecipe struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	// Image is a key that changes with the picture, as RecipeSummary's.
	Image            string     `json:"image"`
	TotalTimeSeconds int        `json:"totalTimeSeconds"`
	Categories       []Category `json:"recipeCategory"`
	// Favorite is whether the token's user marked it as a favorite (Recipes sets it).
	Favorite bool `json:"-"`
}

// The recipe list is read RecipesPage recipes at a time, at most RecipesMost in all: a page of the list
// stays within one answer's limit, and the list within the add-on's memory.
const (
	RecipesPage = 500
	RecipesMost = 5000
)

// Recipes is every recipe the token's user sees, by name, and which of them are favorites. A server that
// does not answer for the favorites gives the recipes without them.
func (c Client) Recipes(ctx context.Context) ([]ListedRecipe, error) {
	var out []ListedRecipe
	seen := map[string]bool{}
	for page := 1; len(out) < RecipesMost; page++ {
		q := url.Values{
			"page":           {strconv.Itoa(page)},
			"perPage":        {strconv.Itoa(RecipesPage)},
			"orderBy":        {"name"},
			"orderDirection": {"asc"},
		}
		var got struct {
			Items []ListedRecipe `json:"items"`
		}
		if err := c.get(ctx, "/api/recipes", q, &got); err != nil {
			return nil, err
		}
		for _, r := range got.Items {
			// One added or renamed between two pages moves the rest, and can come twice.
			if r.ID == "" || r.Slug == "" || seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			out = append(out, r)
		}
		if len(got.Items) < RecipesPage {
			break
		}
	}
	var fav struct {
		Ratings []struct {
			RecipeID   string `json:"recipeId"`
			IsFavorite bool   `json:"isFavorite"`
		} `json:"ratings"`
	}
	if err := c.get(ctx, "/api/users/self/favorites", nil, &fav); err != nil {
		return out, nil
	}
	favorite := map[string]bool{}
	for _, r := range fav.Ratings {
		favorite[r.RecipeID] = r.IsFavorite
	}
	for i := range out {
		out[i].Favorite = favorite[out[i].ID]
	}
	return out, nil
}
