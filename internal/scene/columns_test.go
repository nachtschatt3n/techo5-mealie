package scene_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/hosttest"
	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/modeltest"
	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
)

// A made-up weekly list of 33 items to buy, none labeled, none checked: the shape (count, word lengths)
// on which the add-on once split its columns elsewhere than native.
var weekly = []string{
	"fresh rigatoni (500 g)", "pistachios (20 g)", "flat-leaf parsley (10 g)", "garlic cloves (2 + 2)",
	"vegetable stock (24 g)", "grated hard cheese (120 g)", "ricotta (250 g)", "pasta water for the sauce",
	"lemon (1)", "pecorino (60 g)", "onion (2)", "olive oil", "butter (50 g)", "spinach (100 g)",
	"cherry tomatoes (250 g)", "basil (1 bunch)",
	"celery sticks (2)", "linguine (500 g)", "yogurt (150 g)", "red peppers (2)", "spring onions (4)",
	"lime (1)", "black beans, tins (2)", "chopped tomatoes, tins (2)", "sweetcorn (1 tin)", "lentils (500 g)",
	"chili (1)", "cumin", "sour cream (200 g)", "tortillas (8)", "cheddar (200 g)", "cilantro (1 bunch)",
	"avocado (2)",
}

type item struct {
	text, label string
	checked     bool
}

func shopPage(t *testing.T, items []item, doneOpen bool) api.Block {
	t.Helper()
	m, _ := newModel(t, 1280, 800)
	var raw []map[string]any
	for i, it := range items {
		r := map[string]any{"id": fmt.Sprintf("i%02d", i), "display": it.text, "position": i, "checked": it.checked}
		if it.label != "" {
			r["label"] = map[string]any{"id": "lab-" + it.label, "name": it.label, "color": "#4caf50"}
		}
		raw = append(raw, r)
	}
	b, _ := json.Marshal(map[string]any{"id": "L1", "name": "Weekly", "listItems": raw})
	var l mealie.List
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	m.ShoppingDone(due(t, m, model.FetchShopping), modeltest.Lists()[:1], l, nil)
	if doneOpen {
		m.FoldDone()
	}
	return scene.Page(m.Snapshot(""), "en")
}

// column is a list's lines: "# Label" for a heading, the item's words without the box.
func column(l api.Block) []string {
	var out []string
	for _, s := range l.Sections {
		if s.Heading != "" {
			out = append(out, "# "+s.Heading)
		}
		for _, it := range s.Items {
			for _, w := range hosttest.Texts(it) {
				out = append(out, strings.TrimPrefix(strings.TrimPrefix(w, scene.BoxOpen+" "), scene.BoxChecked+" "))
			}
		}
	}
	return out
}

// nativeColumns lays the items out as the native page does (meals_shopping.go buildShop, then
// shopPlace with hs = shopHeadH 40 for a heading, shopRowH 64 for every other row), as the two columns'
// lines.
func nativeColumns(items []item, doneOpen bool) (a, b []string) {
	type row struct {
		text string
		h    int
		head bool
	}
	var rows []row
	var order []string
	byLabel := map[string][]string{}
	var done []string
	toBuy := 0
	for _, it := range items {
		switch {
		case it.checked:
			done = append(done, it.text)
		default:
			if _, ok := byLabel[it.label]; !ok && it.label != "" {
				order = append(order, it.label)
			}
			byLabel[it.label] = append(byLabel[it.label], it.text)
			toBuy++
		}
	}
	for _, t := range byLabel[""] {
		rows = append(rows, row{t, 64, false})
	}
	for _, lab := range order {
		rows = append(rows, row{"# " + lab, 40, true})
		for _, t := range byLabel[lab] {
			rows = append(rows, row{t, 64, false})
		}
	}
	if toBuy == 0 && len(done) > 0 {
		rows = append(rows, row{"Nothing to buy", 64, false})
	}
	if len(done) > 0 {
		rows = append(rows, row{fmt.Sprintf("%s Done (%d)", map[bool]string{false: scene.FoldClosed, true: scene.FoldOpen}[doneOpen], len(done)), 64, true})
		if doneOpen {
			for _, t := range done {
				rows = append(rows, row{t, 64, false})
			}
		}
	}
	total := 0
	for _, r := range rows {
		total += r.h
	}
	split := 0
	for acc := 0; split < len(rows) && acc+rows[split].h <= (total+1)/2; split++ {
		acc += rows[split].h
	}
	split = max(split, 1)
	for split > 0 && rows[split-1].head {
		split--
	}
	if split == 0 {
		split = len(rows)
	}
	for i, r := range rows {
		if i < split {
			a = append(a, r.text)
		} else {
			b = append(b, r.text)
		}
	}
	return a, b
}

// A 33-item list: native starts the second column with "celery sticks (2)", the 17th of 33; the
// add-on split by count, rounding up, and put it at the foot of the first column instead.
func TestColumnsSplitAsNative(t *testing.T) {
	var items []item
	for _, w := range weekly {
		items = append(items, item{text: w})
	}
	ls := lists(shopPage(t, items, false))
	if len(ls) != 2 {
		t.Fatalf("%d lists, want 2", len(ls))
	}
	a, b := column(ls[0]), column(ls[1])
	if len(a) != 16 || a[15] != "basil (1 bunch)" || b[0] != "celery sticks (2)" || b[1] != "linguine (500 g)" {
		t.Fatalf("columns split %d/%d: first ends %q, second starts %q", len(a), len(b), a[len(a)-1], b[:2])
	}
}

// Lists of other shapes split where native's do: labeled and unlabeled items mixed (headings are 40
// high, items 64), odd and even counts, a Done block folded and open, everything checked.
func TestColumnsMatchNativeShapes(t *testing.T) {
	mk := func(spec string) []item {
		// "u5 A3 B1 d2": 5 unlabeled, 3 under A, 1 under B, 2 checked.
		var out []item
		for _, f := range strings.Fields(spec) {
			var n int
			fmt.Sscan(f[1:], &n)
			for i := range n {
				it := item{text: fmt.Sprintf("%s item %d", f[:1], i)}
				switch f[0] {
				case 'u':
				case 'd':
					it.checked = true
				default:
					it.label = "Label " + f[:1]
				}
				out = append(out, it)
			}
		}
		return out
	}
	for _, spec := range []string{
		"u33", "u32", "u1", "u2", "u3", "u16 A1", "u5 A3 B1", "u1 A3 B4 C2", "A1 B1 C1 D1", "A7",
		"u33 d3", "u4 A2 d1", "u10 A5 B5 d6", "d4", "u1 d9", "A3 B3 C3 d2",
	} {
		for _, open := range []bool{false, true} {
			items := mk(spec)
			wantA, wantB := nativeColumns(items, open)
			ls := lists(shopPage(t, items, open))
			var gotA, gotB []string
			gotA = column(ls[0])
			if len(ls) > 1 {
				gotB = column(ls[1])
				// The add-on repeats a group's heading at the head of the second column; native does not.
				if len(gotB) > 0 && strings.HasPrefix(gotB[0], "# ") && (len(wantB) == 0 || gotB[0] != wantB[0]) {
					gotB = gotB[1:]
				}
			}
			if len(wantB) == 0 && len(ls) == 1 {
				// One column natively (all rows in the first) is one list in the add-on.
				gotA = column(ls[0])
			}
			if !slices.Equal(gotA, wantA) || !slices.Equal(gotB, wantB) {
				t.Errorf("%q open=%v:\n add-on %q | %q\n native %q | %q", spec, open, gotA, gotB, wantA, wantB)
			}
		}
	}
}
