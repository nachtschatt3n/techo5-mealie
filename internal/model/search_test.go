package model

import (
	"strings"
	"testing"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
)

func TestFind(t *testing.T) {
	var rs []mealie.ListedRecipe
	for _, n := range []string{"Bibimbap", "Gemüsesuppe", "Käsekuchen", "Kimchi Fried Rice", "Kimchi-jjigae", "Nussecken", "Weißbrot"} {
		rs = append(rs, mealie.ListedRecipe{Name: n})
	}
	for query, want := range map[string]string{
		"":           "Bibimbap,Gemüsesuppe,Käsekuchen,Kimchi Fried Rice,Kimchi-jjigae,Nussecken,Weißbrot",
		"kimchi":     "Kimchi Fried Rice,Kimchi-jjigae",
		"rice KIM":   "Kimchi Fried Rice",
		"jj":         "Kimchi-jjigae",
		"gemuse":     "Gemüsesuppe",
		"Gemüse":     "Gemüsesuppe",
		"ka\u0308se": "Käsekuchen",
		"weiss":      "Weißbrot",
		"su":         "Gemüsesuppe",
		"b":          "Bibimbap,Weißbrot", // a word it starts comes first
		"k":          "Käsekuchen,Kimchi Fried Rice,Kimchi-jjigae,Nussecken",
		"pizza":      "",
	} {
		var got []string
		for _, r := range find(rs, query) {
			got = append(got, r.Name)
		}
		if g := strings.Join(got, ","); g != want {
			t.Errorf("find %q = %s, want %s", query, g, want)
		}
	}
}

func TestType(t *testing.T) {
	m := &Model{Now: time.Now, Loc: time.UTC}
	m.Type("a")
	if m.recipes.query != "" {
		t.Error("typed with no search open")
	}
	m.Search(true, "")
	for _, k := range []string{KeySpace, KeyDelete, "a", "b", KeySpace, KeySpace, "c", KeyDelete} {
		m.Type(k)
	}
	if m.recipes.query != "ab " {
		t.Errorf("typed %q", m.recipes.query)
	}
	for range 2 * SearchMost {
		m.Type("x")
	}
	if n := len(m.recipes.query); n != SearchMost {
		t.Errorf("%d characters, want %d", n, SearchMost)
	}
	m.Search(true, strings.Repeat("ü", 200))
	m.Type(KeyDelete)
	if n := len([]rune(m.recipes.query)); n != SearchMost-1 {
		t.Errorf("%d characters after delete", n)
	}
	m.Type(KeyClear)
	if m.recipes.query != "" {
		t.Error("clear left something")
	}
}
