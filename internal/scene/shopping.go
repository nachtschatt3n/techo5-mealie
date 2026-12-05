package scene

import (
	"encoding/json"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/text"
)

// Shopping is the Shopping view's body: the header (led by the view chips on a landscape screen), the
// offline line when the last refresh failed, then the list (two lists side by side on a landscape
// screen, balanced, one upright).
func Shopping(s model.Snapshot, lang string, chips []api.Block) []api.Block {
	sh := s.Shop
	if st, ok := feedState(sh.FeedSnap, lang); ok {
		return append(top(chips), st...)
	}
	out := []api.Block{Header(s, lang, chips)}
	out = append(out, Offline(sh.FeedSnap, s, lang)...)
	if sh.Empty {
		return append(out, State(IconCart, text.T(lang, "meals_nothing_to_buy"), false, lang)...)
	}
	cols := shopColumns(sh, lang, s.Layout.Landscape())
	if len(cols) == 1 {
		return append(out, withWeight(withID(list(cols[0]...), IDShopA), 1))
	}
	row := api.Row(withWeight(withID(list(cols[0]...), IDShopA), 1), withWeight(withID(list(cols[1]...), IDShopB), 1))
	return append(out, withWeight(row, 1))
}

// Header is the strip over the list (id hdr, patched as the count, Undo and the note change): the view
// chips (landscape), the list's name (a chip that cycles the lists when there is more than one), "N to
// buy" in small words (hidden while the save failure shows), Undo for 5 s after a check, and "updated
// 09:30" or "Couldn't save, try again". With too little room the note gives way first.
func Header(s model.Snapshot, lang string, chips []api.Block) api.Block {
	sh := s.Shop
	name := sh.ListName
	if name == "" {
		name = text.T(lang, "meals_shopping_list")
	}
	var kids []api.Block
	if sh.Lists > 1 {
		kids = append(kids, api.Chip(IDListNext, Label(name), IconChevronDown))
	} else {
		kids = append(kids, lines(bold(Text(name, api.SizeBody)), 1))
	}
	if !sh.Failed {
		kids = append(kids, lines(Text(text.T(lang, "meals_to_buy", sh.ToBuy), api.SizeSmall), 1))
	}
	if sh.Undo {
		kids = append(kids, api.Button(IDUndo, text.T(lang, "meals_undo"), ""))
	}
	note := ""
	switch {
	case sh.Failed:
		note = text.T(lang, "meals_save_failed")
	case !sh.Fetched.IsZero():
		note = text.T(lang, "meals_updated", text.Clock(sh.Fetched.In(s.Now.Location()), s.Hour12))
	}
	kids = append(kids, withWeight(lines(align(Text(note, api.SizeSmall), "end"), 1), 1))
	if note == "" {
		kids[len(kids)-1] = withWeight(api.Spacer(), 1)
	}
	r := withID(api.Row(lead(chips, kids...)...), IDHeader)
	if len(chips) > 0 {
		r.Spacing = "small"
	}
	return r
}

// ItemRow is one item: the checkbox icon (IconBoxOpen or IconBoxChecked) leading its words, on one line
// as natively; the whole row is what a tap checks or unchecks (item_<key>).
func ItemRow(it model.ShopItem) api.Block {
	r := boxed(api.Row(lines(Text(text.Clean(it.Text, false), api.SizeBody), 1)), it.Checked)
	r.ID = ItemID(it.Key)
	return r
}

// DoneRow is the Done block's fold: "► Done (n)", "▼" when open, folded at first; no icon, so it is a
// line tall as the items are.
func DoneRow(n int, open bool, lang string) api.Block {
	fold := FoldClosed
	if open {
		fold = FoldOpen
	}
	r := api.Row(lines(bold(Text(fold+" "+text.T(lang, "meals_done_count", n), api.SizeBody)), 1))
	r.ID = IDDoneFold
	return r
}

// shopEntry is one line of the list before it is dealt to its columns: a heading, or an item.
type shopEntry struct {
	heading bool
	fold    bool   // the Done block's fold
	name    string // a heading's
	color   string
	block   api.Block
	group   int // the group it belongs to; -1 for the Done block
}

// ShopBudget is the most the item rows of one page may come to as JSON, so that with the headings, the
// header and the switcher the page stays within the scene's 64 KB.
const ShopBudget = 44 << 10

// shopColumns are the list's sections, in one column or two. Two are filled down the first and then the
// second, balanced by the native rows' heights (shopSplit), a heading or the Done fold never left alone
// at the foot of the first; a group split between them repeats its heading. A list longer than a page (Cap
// items, or fewer when their rows would come to more than ShopBudget) is drawn a page at a time, "Show
// more" ending it (more_<first item of the next page>; "Back to the top", more_0, on the last).
func shopColumns(sh model.ShopSnap, lang string, two bool) [][]api.Section {
	var es []shopEntry
	k := 0     // the items so far, unchecked then done
	drawn := 0 // the items on this page
	bytes := 0 // their rows' JSON
	end := -1  // the first item past this page, -1 while the page has room
	in := func(row api.Block) bool {
		k++
		i := k - 1
		if i < sh.Offset || end >= 0 {
			return false
		}
		b, _ := json.Marshal(row)
		if drawn >= sh.Cap || (drawn > 0 && bytes+len(b) > ShopBudget) {
			end = i
			return false
		}
		drawn++
		bytes += len(b)
		return true
	}
	for gi, g := range sh.Groups {
		color := ""
		if g.Label != "" {
			color = SectionColor(g.Color)
		}
		var rows []shopEntry
		for _, it := range g.Items {
			if row := ItemRow(it); in(row) {
				rows = append(rows, shopEntry{name: g.Label, color: color, block: row, group: gi})
			}
		}
		if len(rows) > 0 && g.Label != "" {
			es = append(es, shopEntry{heading: true, name: g.Label, color: color, group: gi})
		}
		es = append(es, rows...)
	}
	var doneRows []shopEntry
	if sh.DoneOpen {
		for _, it := range sh.Done {
			if row := ItemRow(it); in(row) {
				doneRows = append(doneRows, shopEntry{block: row, group: -1})
			}
		}
	}
	if end >= 0 || sh.Offset > 0 {
		key, next := "addon_show_more", end
		if end < 0 {
			key, next = "addon_show_first", 0
		}
		more := api.Row(Text(text.T(lang, key), api.SizeBody))
		more.ID, more.Icon = numbered(PrefixMore, next), IconMore
		es = append(es, shopEntry{block: more, group: len(sh.Groups)})
	}
	if len(sh.Done) > 0 || len(sh.Groups) == 0 {
		if sh.ToBuy == 0 && len(sh.Groups) == 0 {
			es = append(es, shopEntry{block: lines(Text(text.T(lang, "meals_nothing_to_buy"), api.SizeBody), 1), group: -1})
		}
		if len(sh.Done) > 0 {
			es = append(es, shopEntry{fold: true, block: DoneRow(len(sh.Done), sh.DoneOpen, lang), group: -1})
			es = append(es, doneRows...)
		}
	}
	split := len(es)
	if two {
		split = shopSplit(es)
	}
	if split == 0 || split == len(es) {
		return [][]api.Section{sections(es, false)}
	}
	return [][]api.Section{sections(es[:split], false), sections(es[split:], true)}
}

// The native rows' heights (meals_shopping.go shopRowH = mealsTarget 64, shopHeadH 40): what the two
// columns are balanced by. A heading is shorter than an item, so balancing by count would not split
// where the native page does.
const (
	shopRowH  = 64
	shopHeadH = 40
)

func (e shopEntry) h() int {
	if e.heading {
		return shopHeadH
	}
	return shopRowH
}

// shopSplit is how many entries the first of two columns takes, as the native page splits its rows
// (meals_shopping.go shopPlace): as many as fit in half the height, rounded up, so that an odd count
// leaves the first column the shorter; at least one; a heading or the Done fold never left at the foot
// of the first, away from what follows it; and all in one column when nothing is left for the first.
func shopSplit(es []shopEntry) int {
	total := 0
	for _, e := range es {
		total += e.h()
	}
	split := 0
	for acc := 0; split < len(es) && acc+es[split].h() <= (total+1)/2; split++ {
		acc += es[split].h()
	}
	split = max(split, 1)
	for split > 0 && (es[split-1].heading || es[split-1].fold) {
		split--
	}
	if split == 0 {
		split = len(es)
	}
	return split
}

// sections turns entries into a list's sections: a new one at each heading, and one for the Done
// block. cont is the second column, whose first group, when it carries on from the first, repeats its
// heading.
func sections(es []shopEntry, cont bool) []api.Section {
	var out []api.Section
	cur := -2
	for i, e := range es {
		switch {
		case e.heading:
			out = append(out, api.Section{Heading: Heading(e.name), Color: e.color, Items: []api.Block{}})
			cur = e.group
			continue
		case e.group != cur:
			sec := api.Section{Items: []api.Block{}}
			if e.group == -1 {
				sec.Color = "dim"
			} else if cont && i == 0 && e.name != "" {
				sec.Heading, sec.Color = Heading(e.name), e.color
			}
			out = append(out, sec)
			cur = e.group
		}
		out[len(out)-1].Items = append(out[len(out)-1].Items, e.block)
	}
	if len(out) == 0 {
		out = []api.Section{{Items: []api.Block{}}}
	}
	return out
}
