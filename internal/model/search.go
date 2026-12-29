package model

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
)

// The search of the Recipes view: words typed on the page's own letter keys, or given by Home Assistant,
// looked for in the names of all the recipes.

// SearchMost is the most characters of a search.
const SearchMost = 40

// The keys beside the letters: what Type takes for them.
const (
	KeySpace  = "space"
	KeyDelete = "del"
	KeyClear  = "clear"
)

// folds are the letters the keys do not have, as they are typed: a search is of plain letters.
var folds = strings.NewReplacer(
	"ä", "a", "á", "a", "à", "a", "â", "a", "ã", "a", "å", "a", "ā", "a", "ą", "a", "ă", "a", "æ", "ae",
	"ç", "c", "ć", "c", "č", "c", "ď", "d", "đ", "d", "ð", "d",
	"é", "e", "è", "e", "ê", "e", "ë", "e", "ē", "e", "ę", "e", "ě", "e", "ğ", "g",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ī", "i", "ı", "i", "ł", "l", "ñ", "n", "ń", "n", "ň", "n",
	"ö", "o", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ø", "o", "ō", "o", "ő", "o", "œ", "oe",
	"ř", "r", "ś", "s", "š", "s", "ş", "s", "ș", "s", "ß", "ss", "ť", "t", "ț", "t", "þ", "th",
	"ü", "u", "ú", "u", "ù", "u", "û", "u", "ū", "u", "ů", "u", "ű", "u", "ý", "y", "ÿ", "y",
	"ź", "z", "ż", "z", "ž", "z", "\u0300", "", "\u0301", "", "\u0302", "", "\u0303", "", "\u0308", "",
	"\u030a", "", "\u030c", "", "\u0327", "", "'", "", "’", "")

func fold(s string) string { return folds.Replace(strings.ToLower(s)) }

// Search opens the search with words in it ("" for none yet), or leaves it when on is false. A search is
// of all the recipes, whatever the filter was.
func (m *Model) Search(on bool, words string) {
	s := &m.recipes
	s.searching, s.query, s.offset = on, "", 0
	if on {
		s.filter = ""
		s.query = strings.TrimLeft(words, " ")
		if r := []rune(s.query); len(r) > SearchMost {
			s.query = string(r[:SearchMost])
		}
	}
	m.Touched()
}

// Type is one key of the search: a letter, or KeySpace, KeyDelete or KeyClear.
func (m *Model) Type(key string) {
	s := &m.recipes
	if !s.searching {
		return
	}
	s.offset = 0
	switch key {
	case KeyClear:
		s.query = ""
	case KeyDelete:
		_, n := utf8.DecodeLastRuneInString(s.query)
		s.query = s.query[:len(s.query)-n]
	default:
		if key == KeySpace {
			key = " "
			if s.query == "" || strings.HasSuffix(s.query, " ") {
				key = ""
			}
		}
		if utf8.RuneCountInString(s.query) < SearchMost {
			s.query += key
		}
	}
	m.Touched()
}

// find is the recipes whose name has every word of the query somewhere in it, those where each starts a
// word of the name first; every recipe for no words.
func find(rs []mealie.ListedRecipe, query string) []mealie.ListedRecipe {
	words := strings.Fields(fold(query))
	if len(words) == 0 {
		return rs
	}
	var first, rest []mealie.ListedRecipe
	for _, r := range rs {
		name := fold(r.Name)
		if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) }) {
			continue
		}
		parts := strings.FieldsFunc(name, func(c rune) bool { return strings.ContainsRune(" -–—/,.()[]&+:\"", c) })
		starts := func(w string) bool {
			return slices.ContainsFunc(parts, func(p string) bool { return strings.HasPrefix(p, w) })
		}
		if slices.ContainsFunc(words, func(w string) bool { return !starts(w) }) {
			rest = append(rest, r)
		} else {
			first = append(first, r)
		}
	}
	return append(first, rest...)
}
