package model

import (
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
)

// ListPick is what decides which shopping list is shown, as it stood when a fetch started: the list the
// page's chip picked, the setting it was picked against, and the setting now.
type ListPick struct {
	Picked, PickedFor, Setting string
}

// ChooseList is the list to show (meals_shopping.go): the one the page's chip picked, as long as it was
// picked against the same setting; else the setting's, by id or name, if Mealie still has it; else the
// first (oldest). ok is false when there are no lists.
func ChooseList(lists []mealie.ListSummary, p ListPick) (mealie.ListSummary, bool) {
	if len(lists) == 0 {
		return mealie.ListSummary{}, false
	}
	if p.Picked != "" && p.PickedFor == p.Setting {
		for _, l := range lists {
			if l.ID == p.Picked {
				return l, true
			}
		}
	}
	if want := strings.TrimSpace(p.Setting); want != "" {
		for _, l := range lists {
			if l.ID == want {
				return l, true
			}
		}
		for _, l := range lists {
			if strings.EqualFold(strings.TrimSpace(l.Name), want) {
				return l, true
			}
		}
	}
	return lists[0], true
}

// override is an item's check as the page shows it while a write of it is on its way: the device's
// value stays until a fetch that started after the write has landed, so nothing flickers.
type override struct {
	checked bool
	pending int       // writes queued or in flight
	doneAt  time.Time // when the last of them was answered
}

// Write is one check or uncheck to send to Mealie: PUT the item as fetched, with checked set.
type Write struct {
	Gen     int
	Item    mealie.Item
	Checked bool
	Client  mealie.Client
}

type shopState struct {
	feed      Feed
	lists     []mealie.ListSummary
	list      mealie.List
	picked    string
	pickedFor string
	over      map[string]*override
	queue     []Write
	writing   bool
	undoID    string
	undoUntil time.Time
	noteUntil time.Time
	doneOpen  bool
	offset    int // the first item drawn, for a list longer than a page holds
}

func (s *shopState) reset() {
	*s = shopState{over: map[string]*override{}}
}

func (s *shopState) pick(c Config) ListPick {
	return ListPick{Picked: s.picked, PickedFor: s.pickedFor, Setting: c.List}
}

// ListPick is what decides which shopping list is shown now: the list the chip picked and the setting.
func (m *Model) ListPick() ListPick { return m.shop.pick(m.cfg) }

// ShoppingDone takes a shopping fetch's result: the lists and the list chosen from them, or why not.
func (m *Model) ShoppingDone(f Fetch, lists []mealie.ListSummary, list mealie.List, err error) {
	if f.Gen != m.gen {
		return
	}
	s := &m.shop
	s.feed.done(m.now(), err, ShopEvery)
	if err != nil {
		return
	}
	if list.ID != s.list.ID {
		s.doneOpen = false
		s.offset = 0
	}
	s.lists, s.list = lists, list
	// An override is dropped once a fetch that started after its write was answered has landed.
	for id, o := range s.over {
		if o.pending == 0 && f.Started.After(o.doneAt) {
			delete(s.over, id)
		}
	}
}

// Lists is the shopping lists Mealie gave last.
func (m *Model) Lists() []mealie.ListSummary { return m.shop.lists }

// ListName is the name of the list shown, "" before one has been read; an unnamed one is fallback.
func (m *Model) ListName(fallback string) string {
	if m.shop.list.ID == "" {
		return ""
	}
	if n := strings.TrimSpace(m.shop.list.Name); n != "" {
		return n
	}
	return fallback
}

// NextList cycles the page to the next list (the chip): the choice is the device's, not saved.
func (m *Model) NextList() bool {
	s := &m.shop
	if len(s.lists) < 2 {
		return false
	}
	i := 0
	for j, l := range s.lists {
		if l.ID == s.list.ID {
			i = j
		}
	}
	s.picked, s.pickedFor = s.lists[(i+1)%len(s.lists)].ID, m.cfg.List
	s.feed.refetch()
	m.Touched()
	return true
}

// Item is the fetched item with index n of the list, and whether there is one.
func (m *Model) Item(n int) (mealie.Item, bool) {
	if n < 0 || n >= len(m.shop.list.Items) {
		return mealie.Item{}, false
	}
	return m.shop.list.Items[n], true
}

// ItemKey is the short key an item's row is named by (item_<key>): 12 hex digits of a hash of its Mealie
// id, which is the same whatever place the item has in the list, so a tap names the item that was drawn
// even when a fetch has since moved the list under it. A Mealie id (a 36-character UUID) is too long for
// a block id itself.
func ItemKey(id string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	return fmt.Sprintf("%012x", h.Sum64()&0xffffffffffff)
}

// ItemByKey is the fetched item whose ItemKey is key, and whether there is one.
func (m *Model) ItemByKey(key string) (mealie.Item, bool) {
	for _, it := range m.shop.list.Items {
		if it.ID != "" && ItemKey(it.ID) == key {
			return it, true
		}
	}
	return mealie.Item{}, false
}

// Checked is whether the page shows the item checked: the device's own value while a write of it is
// pending, else Mealie's.
func (m *Model) Checked(it mealie.Item) bool {
	if o, ok := m.shop.over[it.ID]; ok {
		return o.checked
	}
	return it.Checked
}

// Toggle checks or unchecks the item with the key at once on the page and queues the write. Checking
// offers Undo for 5 s; unchecking does not. An item no longer in the list does nothing.
func (m *Model) Toggle(key string) bool {
	it, ok := m.ItemByKey(key)
	if !ok {
		return false
	}
	m.toggle(it, !m.Checked(it))
	return true
}

func (m *Model) toggle(it mealie.Item, checked bool) {
	s := &m.shop
	now := m.now()
	o := s.over[it.ID]
	if o == nil {
		o = &override{}
		s.over[it.ID] = o
	}
	o.checked = checked
	o.pending++
	s.queue = append(s.queue, Write{Gen: m.gen, Item: it, Checked: checked, Client: m.cfg.Client()})
	s.noteUntil = time.Time{} // a new check or uncheck puts the failure note away (shopState.set)
	if checked {
		s.undoID, s.undoUntil = it.ID, now.Add(UndoFor)
	} else if s.undoID == it.ID {
		s.undoID, s.undoUntil = "", time.Time{}
	}
	m.Touched()
}

// Undo unchecks the item checked last, within 5 s of the check.
func (m *Model) Undo() bool {
	s := &m.shop
	if s.undoID == "" || !m.now().Before(s.undoUntil) {
		return false
	}
	for _, it := range s.list.Items {
		if it.ID == s.undoID {
			m.toggle(it, false)
			return true
		}
	}
	s.undoID = ""
	return false
}

// NextWrite is the next write to send, one at a time; ok false while one is in flight or none waits.
func (m *Model) NextWrite() (Write, bool) {
	s := &m.shop
	if s.writing || len(s.queue) == 0 {
		return Write{}, false
	}
	w := s.queue[0]
	s.queue = s.queue[1:]
	s.writing = true
	return w, true
}

// Writing is whether a write is in flight or waits.
func (m *Model) Writing() bool { return m.shop.writing || len(m.shop.queue) > 0 }

// WriteDone takes a write's answer. A failure puts the box back (unless a later write of the item
// waits) and shows "Couldn't save, try again" for 5 s; a success fetches the list again, since Mealie
// may merge items. An item Mealie no longer has (removed on a phone since the list was read) is no
// failure to try again: the box goes back and the list is read again, without it.
func (m *Model) WriteDone(w Write, err error) {
	s := &m.shop
	if w.Gen != m.gen {
		// A write for settings since replaced: the slot it held was theirs, and went with them.
		return
	}
	s.writing = false
	now := m.now()
	o := s.over[w.Item.ID]
	if o != nil {
		o.pending--
		o.doneAt = now
	}
	if err != nil {
		if errors.Is(err, mealie.ErrNotFound) {
			s.feed.refetch()
		} else {
			s.noteUntil = now.Add(NoteFor)
		}
		if s.undoID == w.Item.ID {
			s.undoID, s.undoUntil = "", time.Time{}
		}
		if o != nil && o.pending <= 0 {
			delete(s.over, w.Item.ID)
		}
		return
	}
	s.feed.refetch()
}

// FoldDone opens or folds the Done block.
func (m *Model) FoldDone() {
	m.shop.doneOpen = !m.shop.doneOpen
	m.Touched()
}

// ShowMore draws the page of a list too long for one scene that starts at item next (as the page's
// "Show more" row names it, more_<next>), and the first again for 0.
func (m *Model) ShowMore(next int) {
	if m.view == Recipes {
		m.recipes.offset = max(next, 0)
	} else {
		m.shop.offset = max(next, 0)
	}
	m.Touched()
}

// ToBuy is how many items the page shows unchecked, and whether the list has been read.
func (m *Model) ToBuy() (int, bool) {
	if !m.shop.feed.Loaded {
		return 0, false
	}
	n := 0
	for _, it := range m.shop.list.Items {
		if it.Text() != "" && !m.Checked(it) {
			n++
		}
	}
	return n, true
}
