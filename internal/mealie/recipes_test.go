package mealie

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestRecipesPagesAndFavorites(t *testing.T) {
	const total = RecipesPage + 3
	favorites := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/users/self/favorites" {
			w.WriteHeader(favorites)
			fmt.Fprint(w, `{"ratings":[{"recipeId":"id1","rating":null,"isFavorite":true}]}`)
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var items []map[string]any
		for i := (page - 1) * RecipesPage; i < min(page*RecipesPage, total); i++ {
			items = append(items, map[string]any{"id": fmt.Sprint("id", i), "slug": fmt.Sprint("s", i), "name": "x",
				"image": nil, "totalTimeSeconds": nil, "recipeCategory": []any{map[string]any{"name": "Soups", "slug": "soups"}}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}))
	defer srv.Close()
	c := Client{URL: srv.URL, Token: "t"}
	rs, err := c.Recipes(context.Background())
	if err != nil || len(rs) != total || !rs[1].Favorite || rs[0].Favorite || rs[0].Categories[0].Slug != "soups" {
		t.Fatalf("%d recipes, %v", len(rs), err)
	}
	favorites = http.StatusNotFound
	if rs, err := c.Recipes(context.Background()); err != nil || len(rs) != total || rs[1].Favorite {
		t.Errorf("without favorites: %d recipes, %v", len(rs), err)
	}
}
