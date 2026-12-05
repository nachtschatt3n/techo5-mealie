package app

// Regressions found by the parity, API-use and correctness reviews of the add-on (each asserts the
// native page's behaviour or the add-on API's rule it was found against).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/fakemealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/hosttest"
	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
	"github.com/nachtschatt3n/techo5-mealie/test/parity"
)

func welcome(r *rig, extra map[string]any) api.Welcome {
	s := map[string]any{"address": r.srv.URL, "token": fakemealie.Token, "keep_awake": true, "card": true}
	for k, v := range extra {
		s[k] = v
	}
	return api.Welcome{API: 1, Addon: "techo5-mealie", Settings: s,
		Device: api.Device{Family: "show", Width: 1280, Height: 800, Language: "en"}}
}

// addon-api.md "What stays": when the connection ends the daemon puts the page away and sends no
// screen.state shown:false. After hello the page is not in view: no awake hold, and step answers as
// native does for a page that is not up.
func TestReconnectForgetsShown(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	if len(r.rec.Ops(api.OpAwakeHold)) != 1 {
		t.Fatal("no hold while cooking")
	}
	rec2 := hosttest.New()
	rec2.Now = r.clk.Now
	r.rec = rec2
	r.a.Connect(rec2, welcome(r, nil))
	r.drain()
	if r.a.Model().Shown() {
		t.Error("after hello the model still thinks the page is shown")
	}
	if n := len(rec2.Ops(api.OpAwakeHold)); n != 0 {
		t.Errorf("%d awake.hold after reconnect, for a page that is not up", n)
	}
	wantErr(t, r.cmd("step", `{"step":"next"}`), ErrNotCooked)
	// Opened again, the recipe is where it was.
	r.shown(true)
	r.touch("view_cooking")
	wantOK(t, r.cmd("step", `{"step":"next"}`), StepAnswer{Step: 1, Of: 3, Text: "Fry the onions for 10 minutes."})
}

// A command's answer that lands after its connection ended is not sent on the next one (its call id is
// the old daemon's), nor does it open the page.
func TestStaleCommandAfterReconnect(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.fake.Delay("/api/recipes/", 300*time.Millisecond)
	r.call++
	r.event(api.EventCommand, api.CommandEvent{Call: r.call, Command: "show", Args: map[string]any{"page": "recipe", "recipe": "tomato-soup"}})
	rec2 := hosttest.New()
	rec2.Now = r.clk.Now
	r.a.Connect(rec2, welcome(r, nil))
	r.drain()
	if n := len(rec2.Replies()); n != 0 {
		t.Errorf("%d replies on the new connection to a call of the old", n)
	}
	if n := len(rec2.Ops(api.OpScreenOpen)); n != 0 {
		t.Errorf("%d screen.open for a command of the old connection", n)
	}
	// Nor does it open the recipe: the new connection did not ask for it.
	if r.a.Model().View() == model.Cooking || r.a.Model().Open() != nil {
		t.Errorf("a command of the old connection opened its recipe: view %v", r.a.Model().View())
	}
}

// A settings test answered after the connection it came on ended is not replied on the next one: the
// call is not the new daemon's.
func TestStaleSettingsTestAfterReconnect(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.fake.Delay("/api/app/about", 300*time.Millisecond)
	r.event(api.EventSettingsTest, api.SettingsTest{Call: 7, Values: map[string]any{"address": r.srv.URL, "token": fakemealie.Token}})
	rec2 := hosttest.New()
	rec2.Now = r.clk.Now
	r.a.Connect(rec2, welcome(r, nil))
	r.drain()
	if n := len(rec2.Ops(api.OpSettingsReply)); n != 0 {
		t.Errorf("%d settings replies on the new connection to a test of the old", n)
	}
	if n := len(r.rec.Ops(api.OpSettingsReply)); n != 0 {
		t.Errorf("%d settings replies on the old connection after it ended", n)
	}
}

// Native mealsPlanRoll refetches once per new day; failures then follow mealsBackoff.
func TestPlanDateRollRespectsBackoff(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.touch("view_plan")
	r.fake.Status("/api/households/mealplans", 500)
	before := r.fake.Count(http.MethodGet, "/api/households/mealplans")
	r.clk.Add(24 * time.Hour)
	for range 20 {
		r.clk.Add(time.Second)
		r.a.Tick()
		r.drain()
	}
	if n := r.fake.Count(http.MethodGet, "/api/households/mealplans") - before; n != 1 {
		t.Errorf("after the date changed with Mealie down, the plan was read %d times in 20 s, want 1 (then the 30 s backoff)", n)
	}
	r.clk.Add(30 * time.Second)
	r.a.Tick()
	r.drain()
	if n := r.fake.Count(http.MethodGet, "/api/households/mealplans") - before; n != 2 {
		t.Errorf("the backoff's retry: %d reads, want 2", n)
	}
}

// Native cookUIState.page shuts the portrait ingredient sheet when the step changes.
func TestPortraitSheetShutsOnPageTurn(t *testing.T) {
	r := newRig(t, rigOpt{w: 800, h: 1280})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	r.touch("next")
	r.touch("sheet")
	if !r.a.Model().Snapshot("").Cook.Sheet {
		t.Fatal("the sheet did not open")
	}
	r.touch("next")
	if r.a.Model().Snapshot("").Cook.Sheet {
		t.Error("the ingredient sheet stayed open on the next step")
	}
}

// Native sameRecipe compares by id: a recipe opened by id (Home Assistant) and then tapped in the plan
// by its slug keeps its step.
func TestSameRecipeByIDThenSlug(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"id-soup"}`)
	r.touch("next")
	r.clk.Add(time.Second)
	r.touch("next")
	if c := r.a.Model().Open(); c == nil || c.Step() != 2 {
		t.Fatal("setup: not on step 2")
	}
	r.touch("view_plan")
	idx := slices.IndexFunc(r.a.Model().PlanEntries(), func(e model.PlanEntry) bool {
		return e.Recipe != nil && e.Recipe.Slug == "tomato-soup"
	})
	if idx < 0 {
		t.Fatal("no tomato soup in the plan")
	}
	r.touch(scene.PlanID(r.a.Model().PlanEntries()[idx].Key))
	if c := r.a.Model().Open(); c == nil || c.Step() != 2 {
		t.Errorf("the same recipe reopened by slug lost its step")
	}
}

// Native: Undo hides while "Couldn't save" shows, and a new check puts the note away.
func TestFailureNoteAndUndo(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.fake.Status("/api/households/shopping/items", 500)
	r.touch(itemID("a2")) // fails
	r.fake.Status("/api/households/shopping/items", 0)
	r.fake.Delay("/api/households/shopping/items", 300*time.Millisecond)
	r.clk.Add(time.Second)
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: itemID("a"), On: api.OnPage}})
	hdr, _ := r.block(scene.IDHeader)
	if hosttest.Has(hdr, "Couldn't save, try again") || !hosttest.Has(hdr, "Undo") {
		t.Errorf("after a new check the header is %q, want Undo and no failure note", hosttest.Texts(hdr))
	}
	r.drain()
	// Failing with Undo up: the note shows, Undo does not.
	r.fake.Status("/api/households/shopping/items", 500)
	r.fake.Delay("/api/households/shopping/items", 0)
	r.touch(itemID("b"))
	hdr, _ = r.block(scene.IDHeader)
	if !hosttest.Has(hdr, "Couldn't save, try again") || hosttest.Has(hdr, "Undo") {
		t.Errorf("while failing the header is %q", hosttest.Texts(hdr))
	}
}

// Native overlays the device's checks before grouping: a checked item leaves its label at once and the
// Done count goes up, before Mealie has answered.
func TestOptimisticCheckRegroups(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.fake.Delay("/api/households/shopping/items", 2*time.Second)
	r.clk.Add(time.Second)
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: itemID("a"), On: api.OnPage}})
	if p := r.page(); !hosttest.Has(p, "Done (2)") || !hosttest.Has(p, "4 to buy") {
		t.Errorf("right after the check the page says %q (native: Done (2) at once)", hosttest.Texts(p))
	}
	r.drain()
}

// Native: a write that went through forces a read (dropping one in flight). The read after the write
// must not be lost to a poll that was already on its way.
func TestWriteDuringFetchRereads(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.fake.Delay("/api/households/shopping/lists", 500*time.Millisecond)
	r.clk.Add(31 * time.Second)
	r.a.Tick() // the poll starts, slow
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: itemID("a"), On: api.OnPage}})
	r.drain()
	log := r.fake.Log()
	put := slices.IndexFunc(log, func(q fakemealie.Request) bool { return q.Method == http.MethodPut })
	if put < 0 {
		t.Fatal("no write")
	}
	if !slices.ContainsFunc(log[put+1:], func(q fakemealie.Request) bool {
		return q.Method == http.MethodGet && strings.HasPrefix(q.Path, "/api/households/shopping/lists")
	}) {
		t.Error("no read of the list after the write that landed while a poll was in flight")
	}
}

// The same for the list chip: another list picked during a slow poll is read as soon as it lands.
func TestNextListDuringFetch(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	if _, ok := r.block(scene.IDListNext); !ok {
		t.Skip("one list in the fixture")
	}
	r.fake.Delay("/api/households/shopping/lists", 300*time.Millisecond)
	r.clk.Add(31 * time.Second)
	r.a.Tick()
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: scene.IDListNext, On: api.OnPage}})
	r.drain()
	if name := r.a.Model().ListName(""); name == "Weekly" {
		t.Errorf("the list picked during a poll is not shown: %q", name)
	}
}

// Words: Mealie text with a control or format character (tab, soft hyphen, zero-width space) is
// cleaned, not refused: the page reaches the device.
func TestHiddenCharactersInMealieData(t *testing.T) {
	soup, _ := parity.Read("recipe-tomato-soup.json")
	s := strings.Replace(string(soup), `"name": "Tomato soup"`, `"name": "Tomato`+"\u00ad"+`soup\r\n"`, 1)
	s = strings.Replace(s, `"display": "2 onions"`, `"display": "2\tonions`+"\u200b\ufeff"+`"`, 1)
	r := newRig(t, rigOpt{fixtures: fixturesWith(t, map[string]string{"recipe-tomato-soup.json": s})})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	if _, ok := r.block(scene.IDServings); !ok {
		t.Fatalf("the Cooking overview never reached the device; page texts %q", hosttest.Texts(r.page()))
	}
	if !hosttest.Has(r.page(), "Tomatosoup") || !hosttest.Has(r.page(), "2 onions") {
		t.Errorf("cleaned words: %q", hosttest.Texts(r.page()))
	}
	if err := api.ValidScene(api.OnPage, r.page(), nil); err != nil {
		t.Errorf("the page sent is invalid: %v", err)
	}
}

// Images: a Mealie original over images.MaxPixels falls back to min-original instead of no photo.
func TestPhotoFallsBackWhenOriginalTooBig(t *testing.T) {
	fake, err := fakemealie.NewFrom(fixturesWith(t, nil), "")
	if err != nil {
		t.Fatal(err)
	}
	big := bigPNG(2600, 1800) // 4.68 MP
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.Contains(q.URL.Path, "/images/original.webp") {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(big)
			return
		}
		fake.ServeHTTP(w, q)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(fake.Release)
	r := newRig(t, rigOpt{w: 800, h: 1280, settings: map[string]any{"address": srv.URL, "token": fakemealie.Token, "keep_awake": true, "card": true}})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"lentil-curry"}`)
	r.clk.Add(time.Second)
	r.a.Tick()
	r.drain()
	if _, ok := r.rec.Images()[scene.PhotoName]; !ok {
		t.Error("no photo put: a too-large original does not fall back to min-original")
	}
}

// An original that takes all of its time leaves min-original its own: the photo is put from it.
func TestPhotoFallbackAfterTheOriginalTimesOut(t *testing.T) {
	fake, err := fakemealie.NewFrom(fixturesWith(t, nil), "")
	if err != nil {
		t.Fatal(err)
	}
	var originals, smaller atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch {
		case strings.Contains(q.URL.Path, "/images/original.webp"):
			originals.Add(1)
			<-q.Context().Done() // never answers
			return
		case strings.Contains(q.URL.Path, "/images/min-original.webp"):
			smaller.Add(1)
		}
		fake.ServeHTTP(w, q)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(fake.Release)
	r := newRig(t, rigOpt{imageWait: 200 * time.Millisecond, w: 800, h: 1280, settings: map[string]any{"address": srv.URL, "token": fakemealie.Token, "keep_awake": true, "card": true}})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"lentil-curry"}`)
	r.clk.Add(time.Second)
	r.a.Tick()
	r.drain()
	if _, ok := r.rec.Images()[scene.PhotoName]; !ok || originals.Load() != 1 || smaller.Load() != 1 {
		t.Errorf("photo put %v after %d originals and %d min-originals, want the smaller one after the original timed out", ok, originals.Load(), smaller.Load())
	}
}

// Pictures are fetched and decoded one at a time, however many workers want one, and a worker whose
// time runs out while it waits fetches nothing.
func TestOneImageAtATime(t *testing.T) {
	var now, most, hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		n := now.Add(1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		now.Add(-1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(bigPNG(64, 48))
	}))
	defer srv.Close()
	a := New(Options{Loc: time.UTC, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if _, err := a.image(context.Background(), srv.URL+"/a.png", 32, 32); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if most.Load() != 1 || hits.Load() != 6 {
		t.Errorf("%d fetched at once at most, %d fetches; want 1 and 6", most.Load(), hits.Load())
	}
	a.imageSlot <- struct{}{} // another worker's turn
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := a.image(ctx, srv.URL+"/b.png", 32, 32); err == nil || hits.Load() != 6 {
		t.Errorf("a worker out of time fetched: %v, %d fetches", err, hits.Load())
	}
	<-a.imageSlot
}

func bigPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// A check is shown by patches (the lists keep their scroll), even though the item moves to Done.
func TestCheckIsPatchedNotSet(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.rec.Reset()
	r.touch(itemID("a"))
	for _, c := range r.rec.Ops(api.OpSceneSet) {
		if c.On == api.OnPage {
			t.Errorf("checking an item set the page whole (scroll reset); %d patches", len(r.rec.Ops(api.OpScenePatch)))
		}
	}
	// Upright too: one list.
	r2 := newRig(t, rigOpt{w: 800, h: 1280})
	r2.shown(true)
	r2.rec.Reset()
	r2.touch(itemID("a"))
	for _, c := range r2.rec.Ops(api.OpSceneSet) {
		if c.On == api.OnPage {
			t.Error("upright, checking an item set the page whole")
		}
	}
}

// A recipe that makes 300 still gets its Cooking page, and − and + move by the model's step (two
// servings: the range from 1 to 1200 in at most 1000 steps, as the stepper the chips replaced needed).
func TestServingsOverThousandSteps(t *testing.T) {
	soup, _ := parity.Read("recipe-tomato-soup.json")
	s := strings.Replace(string(soup), `"recipeServings": 4`, `"recipeServings": 300`, 1)
	r := newRig(t, rigOpt{fixtures: fixturesWith(t, map[string]string{"recipe-tomato-soup.json": s})})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	b, ok := r.block(scene.IDServings)
	if !ok {
		t.Fatal("the Cooking page for a 300-serving recipe never reached the device")
	}
	if b.Value == nil || *b.Value != 300 {
		t.Errorf("servings %+v", b)
	}
	r.step(1)
	if b, _ := r.block(scene.IDServings); b.Value == nil || *b.Value != 302 {
		t.Errorf("+ gave %+v, want 302 servings", b)
	}
}

// Budget: a long list of long items is paged by size as well as count, so every page is a scene the
// device takes.
func TestBigShoppingListFits(t *testing.T) {
	var items []string
	long := strings.Repeat("Bio-Vollmilch 3,8 % aus der Region, bitte die große Flasche ", 8)
	for i := range 200 {
		items = append(items, fmt.Sprintf(`{"id":"i%d","shoppingListId":"L1","checked":%v,"position":%d,"quantity":1,"note":"","display":%q,"createdAt":"2026-11-01T10:00:00","label":{"id":"l%d","name":"Label %d with a long name","color":"#2196f3"}}`, i, i%3 == 0, i, fmt.Sprintf("%d %s", i, long), i%40, i%40))
	}
	list := `{"id":"L1","name":"Weekly","labelSettings":[],"listItems":[` + strings.Join(items, ",") + `]}`
	r := newRig(t, rigOpt{fixtures: fixturesWith(t, map[string]string{"list-L1.json": list})})
	r.shown(true)
	r.touch("done_fold")
	if !hosttest.Has(r.page(), "Weekly") {
		t.Fatalf("no shopping page: %q", hosttest.Texts(r.page()))
	}
	seen := map[string]bool{}
	for range 10 {
		for _, s := range hosttest.Texts(r.page()) {
			seen[s] = true
		}
		more, ok := find(r.page(), func(b api.Block) bool { return strings.HasPrefix(b.ID, scene.PrefixMore) })
		if !ok {
			t.Fatal("a list of 200 long items without Show more")
		}
		if more.ID == scene.PrefixMore+"0" {
			break
		}
		r.touch(more.ID)
	}
	for i := range 200 {
		if !hasPrefix(seen, fmt.Sprintf("%d Bio", i)) {
			t.Errorf("item %d never shown", i)
			break
		}
	}
}

// hasPrefix is whether a text seen starts with p, after an item's box.
func hasPrefix(seen map[string]bool, p string) bool {
	for s := range seen {
		s = strings.TrimPrefix(strings.TrimPrefix(s, scene.BoxOpen+" "), scene.BoxChecked+" ")
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func find(b api.Block, ok func(api.Block) bool) (api.Block, bool) {
	if ok(b) {
		return b, true
	}
	for _, c := range b.Children {
		if f, found := find(c, ok); found {
			return f, true
		}
	}
	for _, s := range b.Sections {
		for _, c := range s.Items {
			if f, found := find(c, ok); found {
				return f, true
			}
		}
	}
	return api.Block{}, false
}

// step on a page in view and held awake does not call screen.open (limited to 3, then one per 10 s, a
// refusal being a strike); with keep-awake off it lights the screen at most once per 10 s.
func TestStepDoesNotReopenShownPage(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	r.rec.Reset()
	for range 4 {
		r.cmd("step", `{"step":"next"}`)
	}
	if n := len(r.rec.Ops(api.OpScreenOpen)); n != 0 {
		t.Errorf("%d screen.open for 4 step commands on a page in view and held awake", n)
	}
	r2 := newRig(t, rigOpt{})
	r2.a.Connect(r2.rec, welcome(r2, map[string]any{"keep_awake": false}))
	r2.shown(true)
	r2.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	r2.rec.Reset()
	for range 4 {
		r2.cmd("step", `{"step":"next"}`) // a second apart
	}
	if n := len(r2.rec.Ops(api.OpScreenOpen)); n != 1 {
		t.Errorf("keep-awake off: %d screen.open for 4 steps within 10 s, want 1", n)
	}
}

// A refused timer.start is not reported as "already running".
func TestTimerRefusalIsNotAlreadyRunning(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	r.cmd("step", `{"step":"2"}`)
	r.rec.Refuse[api.OpTimerStart] = api.Errorf(api.CodeRateLimited, "timers are started and canceled 8 at once")
	wantErr(t, r.cmd("step", `{"step":"timer"}`), ErrTimerRefused)
	delete(r.rec.Refuse, api.OpTimerStart)
	wantOK(t, r.cmd("step", `{"step":"timer"}`), StepAnswer{Step: 2, Of: 3, Text: "Add the tomatoes and simmer for 20 minutes."})
	wantErr(t, r.cmd("step", `{"step":"timer"}`), ErrRunning)
}

type timersFail struct{ *hosttest.Recorder }

func (timersFail) Timers(context.Context) ([]api.Timer, error) { return nil, errors.New("timeout") }

// A timer.list that fails on a reconnection leaves running pills running, rather than marking them done.
func TestTimerListErrorKeepsPills(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	r.cmd("step", `{"step":"2"}`)
	wantOK(t, r.cmd("step", `{"step":"timer"}`), StepAnswer{Step: 2, Of: 3, Text: "Add the tomatoes and simmer for 20 minutes."})
	r.rec.Reset()
	r.a.Connect(timersFail{r.rec}, welcome(r, nil))
	r.drain()
	if p := r.a.Model().Open().Pills(); len(p) == 0 || p[0].Done {
		t.Error("a still-running timer's pill was marked done because timer.list failed once")
	}
}

// The step page's moves share one debounce (native "nav"): a Next tap and a swipe within 250 ms turn one
// page.
func TestNavDebounceShared(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	r.touch("next")
	r.clk.Add(time.Second)
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: "next", On: api.OnPage}})
	r.clk.Add(100 * time.Millisecond)
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventSwipe, Swipe: api.SwipeEvent{Direction: api.SwipeLeft}})
	r.drain()
	if s := r.a.Model().Open().Step(); s != 2 {
		t.Errorf("a tap and a swipe 100 ms apart: step %d, want 2", s)
	}
}

// A Spot or a Dot has no card: the plan is not fetched for one.
func TestNoFetchesWithoutScreen(t *testing.T) {
	r := newRig(t, rigOpt{family: "spot"})
	for range 3 {
		r.clk.Add(10 * time.Minute)
		r.a.Tick()
		r.drain()
	}
	if n := len(r.fake.Log()); n != 0 {
		t.Errorf("%d requests to Mealie from a device with no screen", n)
	}
}

// The photo is let go 10 s after the page left view on Cooking, as when it left Cooking.
func TestPhotoLetGoWhenHidden(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"lentil-curry"}`)
	r.clk.Add(time.Second)
	r.a.Tick()
	r.drain()
	if _, ok := r.rec.Images()[scene.PhotoName]; !ok {
		t.Fatal("no photo")
	}
	r.shown(false)
	for range 12 {
		r.clk.Add(time.Second)
		r.a.Tick()
		r.drain()
	}
	if _, ok := r.rec.Images()[scene.PhotoName]; ok {
		t.Error("the photo is held with the page put away")
	}
}

// show shopping names the list on the screen: the one the chip cycled to, not the setting's.
func TestShowShoppingNamesPickedList(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.touch("list_next")
	if !hosttest.Has(r.page(), "Party") {
		t.Fatal("setup: the chip did not show Party")
	}
	wantOK(t, r.cmd("show", `{"page":"shopping"}`), ShowAnswer{Page: "shopping", Title: "Party"})
}

// A photo read for a recipe left before it came (A, then B, then A again while B's was on its way) is
// not put: A's page keeps A's picture.
func TestStalePhotoNotPut(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"lentil-curry"}`)
	if r.a.Model().Photo() != scene.PhotoName {
		t.Fatal("setup: no photo for the first recipe")
	}
	first, held := r.a.Model().Open().Recipe, r.a.photoURL
	puts := len(r.rec.Ops(api.OpImagePut))
	r.fake.Delay("/api/media/recipes/id-tomato-soup", 300*time.Millisecond)
	r.a.Model().OpenLoaded(mealie.Recipe{ID: "id-tomato-soup", Slug: "tomato-soup", Name: "Tomato soup", Image: "k-tomato-soup"}, "tomato-soup", 1)
	r.a.settle()
	if !r.a.photoBusy {
		t.Fatal("setup: the second recipe's photo is not on its way")
	}
	r.a.Model().OpenLoaded(first, first.Slug, 1)
	r.a.settle()
	r.drain()
	if n := len(r.rec.Ops(api.OpImagePut)) - puts; n != 0 {
		t.Errorf("%d photos put after coming back to the first recipe, whose photo was held", n)
	}
	if r.a.photoURL != held || r.a.Model().Photo() != scene.PhotoName {
		t.Errorf("the photo held is %q, want %q", r.a.photoURL, held)
	}
}

// A show that lands after a later show, or after a tap that moved the page, answers but leaves the page
// where the later one put it.
func TestLateShowKeepsNewerPage(t *testing.T) {
	send := func(r *rig, args map[string]any) uint64 {
		r.call++
		r.clk.Add(time.Second)
		r.event(api.EventCommand, api.CommandEvent{Call: r.call, Command: "show", Args: args, From: "action"})
		return r.call
	}

	r := newRig(t, rigOpt{})
	r.shown(true)
	r.fake.Delay("/api/recipes/tomato-soup", 300*time.Millisecond)
	slow := send(r, map[string]any{"page": "recipe", "recipe": "tomato-soup"})
	wantOK(t, r.cmd("show", `{"page":"recipe","recipe":"lentil-curry"}`), ShowAnswer{Page: "cooking", Title: "Lentil curry"})
	wantOK(t, r.reply(slow), ShowAnswer{Page: "cooking", Title: "Tomato soup"})
	if r.a.Model().Slug() != "lentil-curry" {
		t.Errorf("the late show put up %q over the newer recipe", r.a.Model().Slug())
	}

	u := newRig(t, rigOpt{})
	u.shown(true)
	u.fake.Delay("/api/households/mealplans", 300*time.Millisecond)
	slow = send(u, map[string]any{"page": "today"})
	u.touch("view_plan")
	u.drain()
	wantOK(t, u.reply(slow), ShowAnswer{Page: "cooking", Title: "Lentil curry"})
	if v := u.a.Model().View(); v != model.Plan {
		t.Errorf("the late show today switched the tapped Plan to %v", v)
	}
}

// A plan row is named by its entry, not its place: a tap that lands after a fetch has put another entry
// before it opens the recipe that was drawn.
func TestPlanTapNamesEntry(t *testing.T) {
	today := parity.Today.Format("2006-01-02")
	r := newRig(t, rigOpt{fixtures: fixturesWith(t, map[string]string{"mealplans.json": planOf(
		entry(40, today, "dinner", "lentil-curry", "Lentil curry"))})})
	r.shown(true)
	r.touch("view_plan")
	id := scene.PlanID(r.a.Model().PlanEntries()[0].Key)
	if _, ok := r.block(id); !ok {
		t.Fatalf("no row %s", id)
	}
	// A fetch puts a lunch before the dinner, then the tap on the dinner's row comes.
	r.a.Model().PlanDone(model.Fetch{Gen: r.a.Model().Gen(), Client: r.a.Model().Config().Client(), From: parity.Today},
		[]mealie.Entry{
			{ID: 41, Date: today, Type: "lunch", Recipe: &mealie.RecipeSummary{ID: "id-tomato-soup", Slug: "tomato-soup", Name: "Tomato soup"}},
			{ID: 40, Date: today, Type: "dinner", Recipe: &mealie.RecipeSummary{ID: "id-lentil-curry", Slug: "lentil-curry", Name: "Lentil curry"}},
		}, nil)
	r.touch(id)
	if slug := r.a.Model().Slug(); slug != "lentil-curry" {
		t.Errorf("the dinner's row opened %q", slug)
	}
}

// Next on a recipe's last step finishes it and goes to the plan, as the Finish chip does: a slow show that
// lands after it leaves the plan up rather than opening its recipe over it.
func TestLateShowAfterLastNext(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	for i := 0; i < 20 && !r.a.Model().Open().Last(); i++ {
		r.touch("next")
	}
	if !r.a.Model().Open().Last() {
		t.Fatal("not on the last step")
	}
	r.fake.Delay("/api/recipes/lentil-curry", 300*time.Millisecond)
	r.call++
	slow := r.call
	r.clk.Add(time.Second)
	r.event(api.EventCommand, api.CommandEvent{Call: slow, Command: "show", Args: map[string]any{"page": "recipe", "recipe": "lentil-curry"}, From: "action"})
	r.touch("next") // the last step: Finish
	r.drain()
	wantOK(t, r.reply(slow), ShowAnswer{Page: "cooking", Title: "Lentil curry"})
	if v := r.a.Model().View(); v != model.Plan {
		t.Errorf("the late show put %v over the plan Next on the last step went to", v)
	}
}
