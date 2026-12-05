package app

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/fakemealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/hosttest"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/modeltest"
	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
	"github.com/nachtschatt3n/techo5-mealie/test/parity"
)

// rig is the add-on against a stand-in daemon and a made-up Mealie, on a clock the test moves.
type rig struct {
	t      *testing.T
	a      *App
	rec    *hosttest.Recorder
	fake   *fakemealie.Fake
	srv    *httptest.Server
	clk    *modeltest.Clock
	dir    string
	call   uint64
	person []time.Time // when somebody asked: commands and taps
}

type rigOpt struct {
	fixtures  fs.FS
	settings  map[string]any
	family    string
	w, h      int
	version   string // the welcome's Device.Version
	noColors  bool   // the stand-in daemon refuses section colors, as v1.6.55 does
	noLine    bool   // the stand-in daemon refuses a card's form, as one before the line card does
	imageWait time.Duration
	// log, when set, takes every log line, Info and up, besides the test's own log.
	log io.Writer
}

func newRig(t *testing.T, o rigOpt) *rig {
	t.Helper()
	var fake *fakemealie.Fake
	var err error
	if o.fixtures != nil {
		fake, err = fakemealie.NewFrom(o.fixtures, "")
	} else {
		fake, err = fakemealie.New("")
	}
	if err != nil {
		t.Fatal(err)
	}
	srv := fake.Start()
	t.Cleanup(srv.Close)
	t.Cleanup(fake.Release) // runs first: requests waiting out a Delay let go
	clk := modeltest.NewClock()
	rec := hosttest.New()
	rec.Now = clk.Now
	rec.NoColors = o.noColors
	rec.NoCardLine = o.noLine
	r := &rig{t: t, rec: rec, fake: fake, srv: srv, clk: clk, dir: t.TempDir()}
	log := slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if o.log != nil {
		log = slog.New(slog.NewTextHandler(io.MultiWriter(testWriter{t}, o.log), &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	r.a = New(Options{Now: clk.Now, Loc: time.UTC, StateDir: r.dir, ImageWait: o.imageWait, Log: log})
	if o.settings == nil {
		// The card all day (parity.Today is 09:30, before its default hours), so the tests of what it says
		// need no clock moves; TestCardHours tests the hours.
		o.settings = map[string]any{"address": srv.URL, "token": fakemealie.Token, "keep_awake": true, "card": true,
			"card_from": 0.0, "card_until": 24.0}
	}
	if o.family == "" {
		o.family = "show"
	}
	if o.w == 0 {
		o.w, o.h = 1280, 800
	}
	r.a.Connect(rec, api.Welcome{API: 1, Addon: "techo5-mealie", Settings: o.settings,
		Device: api.Device{Family: o.family, Width: o.w, Height: o.h, Language: "en", Version: o.version}})
	return r
}

// itemID is the row id of the fixture's item with the Mealie id.
func itemID(id string) string { return scene.ItemID(model.ItemKey(id)) }

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}

func (r *rig) drain() {
	r.t.Helper()
	if !r.a.Drain(10 * time.Second) {
		r.t.Fatal("the add-on did not settle in 10 s")
	}
}

func (r *rig) shown(on bool) {
	r.clk.Add(time.Second)
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventScreenState, State: api.ScreenStateEvent{On: api.OnPage, Shown: on}})
	r.drain()
}

func (r *rig) touch(id string) {
	r.clk.Add(time.Second)
	r.person = append(r.person, r.clk.Now())
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: id, On: api.OnPage}})
	r.drain()
}

// step is a tap on the servings stepper's + (1) or − (-1): the change the device sends, the number it
// made the stepper as the page last showed it, held to its range. At an end it sends nothing, as the
// device draws that button faint and does nothing on it.
func (r *rig) step(dir int) {
	r.t.Helper()
	b, ok := r.block(scene.IDServings)
	if !ok || b.Type != api.BlockStepper {
		r.t.Fatalf("no servings stepper: %+v", b)
	}
	v := b.Stepped(dir)
	if v == *b.Value {
		return
	}
	r.clk.Add(time.Second)
	r.person = append(r.person, r.clk.Now())
	r.rec.Changed(scene.IDServings, v)
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventChange, Change: api.ChangeEvent{ID: scene.IDServings, On: api.OnPage, Value: v}})
	r.drain()
}

func (r *rig) event(name string, v any) {
	b, _ := json.Marshal(v)
	r.a.HandleEvent(api.Event{Event: name, Data: b})
}

// cmd runs a command and returns its reply.
func (r *rig) cmd(name, args string) hosttest.Call {
	r.t.Helper()
	r.call++
	var m map[string]any
	if args != "" {
		if err := json.Unmarshal([]byte(args), &m); err != nil {
			r.t.Fatal(err)
		}
	}
	r.clk.Add(time.Second)
	r.person = append(r.person, r.clk.Now())
	r.event(api.EventCommand, api.CommandEvent{Call: r.call, Command: name, Args: m, From: "action"})
	r.drain()
	return r.reply(r.call)
}

func (r *rig) reply(call uint64) hosttest.Call {
	r.t.Helper()
	for _, c := range r.rec.Replies() {
		if c.Call == call {
			return c
		}
	}
	r.t.Fatalf("no reply to call %d", call)
	return hosttest.Call{}
}

func (r *rig) page() api.Block {
	r.t.Helper()
	p, ok := r.rec.Page()
	if !ok {
		r.t.Fatal("no page")
	}
	return p
}

func (r *rig) block(id string) (api.Block, bool) {
	p := r.page()
	b, ok := p.Find(id)
	if !ok {
		return api.Block{}, false
	}
	return *b, true
}

func wantOK(t *testing.T, c hosttest.Call, want any) {
	t.Helper()
	if !c.OK {
		t.Fatalf("failed: %s", c.Text)
	}
	got := reflect.New(reflect.TypeOf(want)).Interface()
	if err := json.Unmarshal([]byte(c.Text), got); err != nil {
		t.Fatalf("%q: %v", c.Text, err)
	}
	if g := reflect.ValueOf(got).Elem().Interface(); !reflect.DeepEqual(g, want) {
		t.Errorf("answer %+v, want %+v", g, want)
	}
}

func wantErr(t *testing.T, c hosttest.Call, words string) {
	t.Helper()
	if c.OK || c.Text != words {
		t.Errorf("reply ok=%v %q, want the error %q", c.OK, c.Text, words)
	}
}

// fixturesWith is the parity fixtures with some files replaced.
func fixturesWith(t *testing.T, files map[string]string) fs.FS {
	t.Helper()
	m := fstest.MapFS{}
	entries, _ := parity.FS.ReadDir("fixtures")
	for _, e := range entries {
		b, _ := parity.Read(e.Name())
		m[e.Name()] = &fstest.MapFile{Data: b}
	}
	for k, v := range files {
		m[k] = &fstest.MapFile{Data: []byte(v)}
	}
	return m
}

func planOf(entries ...string) string {
	return `{"items":[` + strings.Join(entries, ",") + `]}`
}

func entry(id int, date, kind, slug, name string) string {
	if slug == "" {
		return fmt.Sprintf(`{"id":%d,"date":%q,"entryType":%q,"title":%q,"recipe":null}`, id, date, kind, name)
	}
	return fmt.Sprintf(`{"id":%d,"date":%q,"entryType":%q,"recipeId":"id-%s","recipe":{"id":"id-%s","slug":%q,"name":%q,"image":"k-%s"}}`,
		id, date, kind, slug, slug, slug, name, slug)
}

func TestShowCommands(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	wantOK(t, r.cmd("show", `{"page":"shopping"}`), ShowAnswer{Page: "shopping", Title: "Weekly"})
	wantOK(t, r.cmd("show", `{"page":"plan"}`), ShowAnswer{Page: "plan"})
	if r.a.Model().View() != model.Plan {
		t.Error("show plan did not switch the view")
	}
	wantOK(t, r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`), ShowAnswer{Page: "cooking", Title: "Tomato soup"})
	wantErr(t, r.cmd("show", `{"page":"recipe","recipe":"nope"}`), `mealie: Mealie has no recipe "nope"`)
	wantErr(t, r.cmd("show", `{"page":"recipe"}`), "mealie: page=recipe needs a recipe")
	wantErr(t, r.cmd("show", `{"page":" Bogus "}`), `mealie: unknown page "bogus"`)
	// today: the dinner.
	wantOK(t, r.cmd("show", `{"page":"today"}`), ShowAnswer{Page: "cooking", Title: "Lentil curry"})
	// cooking within 30 min: the recipe kept, at its step.
	r.a.Model().Open().Go(2)
	wantOK(t, r.cmd("show", `{"page":"cooking"}`), ShowAnswer{Page: "cooking", Title: "Lentil curry"})
	if r.a.Model().Open().Step() != 2 {
		t.Error("show cooking lost the step")
	}
	// After 30 min away, cooking is today.
	r.shown(false)
	r.clk.Add(31 * time.Minute)
	r.a.Tick()
	wantOK(t, r.cmd("show", `{"page":"cooking"}`), ShowAnswer{Page: "cooking", Title: "Lentil curry"})
	if r.a.Model().Open().Step() != 0 {
		t.Error("after 30 min the recipe was not opened anew")
	}

	// today: the first cookable entry when there is no dinner; the plan when nothing can be cooked.
	day := parity.Today.Format("2006-01-02")
	r2 := newRig(t, rigOpt{fixtures: fixturesWith(t, map[string]string{"mealplans.json": planOf(
		entry(1, day, "lunch", "tomato-soup", "Tomato soup"), entry(2, day, "breakfast", "pancakes", "Pancakes"),
		entry(3, day, "dinner", "", "Eating out"))})})
	r2.shown(true)
	wantOK(t, r2.cmd("show", `{"page":"today"}`), ShowAnswer{Page: "cooking", Title: "Pancakes"})
	r3 := newRig(t, rigOpt{fixtures: fixturesWith(t, map[string]string{"mealplans.json": planOf(entry(3, day, "dinner", "", "Eating out"))})})
	r3.shown(true)
	wantOK(t, r3.cmd("show", `{"page":"today"}`), ShowAnswer{Page: "plan"})
	r3.fake.Status("/api/households/mealplans", 500)
	wantErr(t, r3.cmd("show", `{"page":"today"}`), "mealie: could not read today's meal plan from Mealie")
	r3.fake.Status("/api/households/mealplans", 0)
	r3.fake.Status("/api/households/shopping", 500)
	wantOK(t, r3.cmd("show", `{"page":"shopping"}`), ShowAnswer{Page: "shopping"})
}

func TestStepCommands(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	wantErr(t, r.cmd("step", `{"step":"next"}`), ErrNotCooked)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	wantOK(t, r.cmd("step", `{"step":"next"}`), StepAnswer{Step: 1, Of: 3, Text: "Fry the onions for 10 minutes."})
	wantOK(t, r.cmd("step", `{"step":"NEXT"}`), StepAnswer{Step: 2, Of: 3, Text: "Add the tomatoes and simmer for 20 minutes."})
	wantOK(t, r.cmd("step", `{"step":"back"}`), StepAnswer{Step: 1, Of: 3, Text: "Fry the onions for 10 minutes."})
	wantOK(t, r.cmd("step", `{"step":"overview"}`), StepAnswer{Step: 0, Of: 3, Text: ""})
	wantErr(t, r.cmd("step", `{"step":"timer"}`), ErrNoTimer)
	wantOK(t, r.cmd("step", `{"step":"first"}`), StepAnswer{Step: 1, Of: 3, Text: "Fry the onions for 10 minutes."})
	wantOK(t, r.cmd("step", `{"step":"2"}`), StepAnswer{Step: 2, Of: 3, Text: "Add the tomatoes and simmer for 20 minutes."})
	wantErr(t, r.cmd("step", `{"step":"9"}`), "mealie: step 9 is not in this recipe, which has 3")
	wantErr(t, r.cmd("step", `{"step":"0"}`), "mealie: step 0 is not in this recipe, which has 3")
	wantOK(t, r.cmd("step", `{"step":"timer"}`), StepAnswer{Step: 2, Of: 3, Text: "Add the tomatoes and simmer for 20 minutes."})
	timers := r.rec.Ops(api.OpTimerStart)
	if len(timers) != 1 || timers[0].Name != "Tomato soup 2" || timers[0].D != 20*time.Minute {
		t.Fatalf("timers %v", timers)
	}
	wantErr(t, r.cmd("step", `{"step":"timer"}`), ErrRunning)
	// Native's accent pill: a selected chip with the stopwatch and no words, the countdown just after it.
	if pill, _ := r.block("pill_0"); len(pill.Children) < 2 || pill.Children[0].ID != "timer_0" || pill.Children[0].Type != api.BlockChip ||
		!pill.Children[0].Selected || pill.Children[0].Label != "" || pill.Children[1].Timer != "local:1" {
		t.Errorf("the running pill is %+v", pill)
	}
	wantErr(t, r.cmd("step", `{"step":"sideways"}`), `mealie: unknown step "sideways"`)
	// A reconnection after the daemon lost the timer: the pill is done, and the page is still taken.
	r.rec.EndTimer("local:1")
	r.rec.Reset()
	r.a.Connect(r.rec, api.Welcome{API: 1, Settings: map[string]any{"address": r.srv.URL, "token": fakemealie.Token},
		Device: api.Device{Family: "show", Width: 1280, Height: 800, Language: "en"}})
	r.drain()
	if pill, _ := r.block("pill_0"); len(pill.Children) != 1 || pill.Children[0].Icon != scene.IconDone {
		t.Errorf("after a lost timer the pill is %+v", pill)
	}
	// Not while the page is away.
	r.shown(false)
	wantErr(t, r.cmd("step", `{"step":"next"}`), ErrNotCooked)
	// Not on another view.
	r.shown(true)
	r.touch("view_plan")
	wantErr(t, r.cmd("step", `{"step":"next"}`), ErrNotCooked)
}

// A tap on a page dot reaches the add-on as change with the dot's number, and goes to that page at once,
// a quick one after a tap on Next too (the host sends a dot only when it is not lit already, so there is
// no wet finger's second tap to swallow); a change of any other block, or off the page, does nothing.
func TestDotsGoToTheirPage(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	change := func(id string, v any, on string) {
		r.person = append(r.person, r.clk.Now())
		r.a.HandleScreen(api.ScreenEvent{Event: api.EventChange, Change: api.ChangeEvent{ID: id, On: on, Value: v}})
		r.drain()
	}
	step := func() int { return r.a.Model().Open().Step() }
	change(scene.IDDots, 2.0, api.OnPage)
	if step() != 2 {
		t.Fatalf("dot 2: on step %d", step())
	}
	if d, _ := r.block(scene.IDDots); d.Value == nil || *d.Value != 2 || d.Count != 4 {
		t.Errorf("the dots after a tap on 2: %+v", d)
	}
	r.touch(scene.IDBack)
	change(scene.IDDots, 3.0, api.OnPage) // within the debounce of Back's tap
	if step() != 3 {
		t.Errorf("a dot just after Back: on step %d", step())
	}
	for _, c := range []struct {
		id, on string
		v      any
	}{{scene.IDDots, api.OnCard, 0.0}, {scene.IDDots, api.OnPage, true}, {scene.IDDots, api.OnPage, 1.5}, {scene.IDServings, api.OnPage, 0.0}} {
		change(c.id, c.v, c.on)
		if step() != 3 {
			t.Errorf("change %s %v on the %s: on step %d", c.id, c.v, c.on, step())
		}
	}
	change(scene.IDDots, 0.0, api.OnPage)
	if step() != 0 {
		t.Errorf("dot 0, the overview: on step %d", step())
	}
}

func TestNotSetUp(t *testing.T) {
	r := newRig(t, rigOpt{settings: map[string]any{"address": "http://mealie.test"}})
	r.shown(true)
	wantErr(t, r.cmd("show", `{"page":"plan"}`), ErrNotSetUp)
	wantErr(t, r.cmd("step", `{"step":"next"}`), ErrNotSetUp)
	if !hosttest.Has(r.page(), "Set up Mealie on the setup page") {
		t.Error("the page does not say to set Mealie up")
	}
	if len(r.fake.Log()) != 0 {
		t.Error("the network was touched without a token")
	}
	bad := newRig(t, rigOpt{settings: map[string]any{"address": "ftp://x", "token": "t"}})
	wantErr(t, bad.cmd("show", `{"page":"plan"}`), ErrNotSetUp)
	// A Spot has no page: commands fail as on a device without Mealie, and no scene is set.
	spot := newRig(t, rigOpt{family: "spot", w: 480, h: 480})
	wantErr(t, spot.cmd("show", `{"page":"plan"}`), ErrNotSetUp)
	if len(spot.rec.Ops(api.OpSceneSet)) != 0 {
		t.Error("a scene was set on a Spot")
	}
}

// Replies are due within 4 s: Mealie is given 3.5.
func TestCommandDeadline(t *testing.T) {
	t.Run("recipe", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, rigOpt{})
		r.shown(true)
		r.fake.Delay("/api/recipes", 6*time.Second)
		start := time.Now()
		r.call++
		r.event(api.EventCommand, api.CommandEvent{Call: r.call, Command: "show", Args: map[string]any{"page": "recipe", "recipe": "lentil-curry"}, From: "action"})
		var c hosttest.Call
		for len(r.rec.Replies()) == 0 && time.Since(start) < 5*time.Second {
			r.a.Drain(50 * time.Millisecond)
		}
		took := time.Since(start)
		c = r.reply(r.call)
		if took > 3600*time.Millisecond {
			t.Errorf("the reply took %s", took)
		}
		wantOK(t, c, ShowAnswer{Page: "cooking", Title: ""})
		if r.a.Model().View() != model.Cooking || !hosttest.Has(r.page(), "Loading…") {
			t.Errorf("the page is %q", hosttest.Texts(r.page()))
		}
		if len(r.rec.Ops(api.OpScreenOpen)) == 0 {
			t.Error("the page was not brought up")
		}
		if r.fake.Count(http.MethodGet, "/api/recipes/") < 2 {
			t.Error("the page does not go on reading the recipe")
		}
	})
	t.Run("today", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, rigOpt{})
		r.fake.Delay("/api/households/mealplans", 6*time.Second)
		start := time.Now()
		r.call++
		r.event(api.EventCommand, api.CommandEvent{Call: r.call, Command: "show", Args: map[string]any{"page": "today"}, From: "action"})
		for len(r.rec.Replies()) == 0 && time.Since(start) < 5*time.Second {
			r.a.Drain(50 * time.Millisecond)
		}
		if took := time.Since(start); took > 3600*time.Millisecond {
			t.Errorf("the reply took %s", took)
		}
		wantErr(t, r.reply(r.call), ErrNoToday)
	})
}

func TestWrites(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.rec.Reset()
	r.touch(itemID("a")) // 2 onions
	// Moved to Done at once (as natively), by patches of the lists (each keeps its scroll), not a set.
	shown := false
	for _, c := range r.rec.Ops(api.OpScenePatch) {
		shown = shown || c.ID == scene.IDShopA || c.ID == scene.IDShopB
	}
	for _, c := range r.rec.Ops(api.OpSceneSet) {
		if c.On == api.OnPage {
			t.Error("a check set the page whole (its lists back at their tops)")
		}
	}
	if !shown {
		t.Fatal("the check was not patched in")
	}
	if hdr, _ := r.block(scene.IDHeader); !hosttest.Has(hdr, "4 to buy") || !hosttest.Has(r.page(), "Done (2)") {
		t.Fatalf("after the check: %q", hosttest.Texts(r.page()))
	}
	if _, ok := r.block(scene.IDUndo); !ok {
		t.Fatal("no Undo after a check")
	}
	writes := r.fake.Writes()
	if len(writes) != 1 {
		t.Fatalf("%d writes", len(writes))
	}
	// The body is the item as fetched, with checked flipped.
	var got []map[string]any
	if err := json.Unmarshal([]byte(writes[0]), &got); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Items []map[string]any `json:"listItems"`
	}
	b, _ := parity.Read("list-L1.json")
	_ = json.Unmarshal(b, &list)
	want := list.Items[0]
	want["checked"] = true
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("PUT body %s, want the fetched item with checked true", writes[0])
	}
	// The check was followed by a fetch.
	last := r.fake.Log()[len(r.fake.Log())-1]
	if last.Method != http.MethodGet || !strings.HasPrefix(last.Path, "/api/households/shopping/lists") {
		t.Errorf("after the write: %v", last)
	}
	r.touch("undo")
	if ws := r.fake.Writes(); len(ws) != 2 || !strings.Contains(ws[1], `"checked":false`) {
		t.Errorf("the undo wrote %v", ws)
	}

	// Writes go one at a time.
	r.fake.Delay("/api/households/shopping/items", 300*time.Millisecond)
	r.clk.Add(time.Second)
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: itemID("b"), On: api.OnPage}})
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: itemID("b2"), On: api.OnPage}})
	r.drain()
	var puts []fakemealie.Request
	for _, q := range r.fake.Log() {
		if q.Method == http.MethodPut {
			puts = append(puts, q)
		}
	}
	if len(puts) != 4 || puts[3].At.Sub(puts[2].At) < 300*time.Millisecond {
		t.Errorf("the writes overlapped: %v", puts)
	}

	// A refused write puts the box back and says so.
	r.fake.Delay("/api/households/shopping/items", 0)
	r.fake.Status("/api/households/shopping/items", 500)
	r.touch(itemID("a2"))
	// (The rig's daemon has no release stamped in, so it gets the checkbox icons.)
	if it, _ := r.block(itemID("a2")); it.Icon != scene.IconBoxOpen || len(it.Children) != 1 || strings.HasPrefix(it.Children[0].Text, scene.BoxOpen) {
		t.Errorf("the failed check stayed: icon %q, %q", it.Icon, hosttest.Texts(it))
	}
	if hdr, _ := r.block(scene.IDHeader); !hosttest.Has(hdr, "Couldn't save, try again") {
		t.Errorf("header %q", hosttest.Texts(hdr))
	}
}

func TestClientErrors(t *testing.T) {
	r := newRig(t, rigOpt{settings: map[string]any{"token": "wrong"}})
	r.a.applySettings(map[string]any{"address": r.srv.URL, "token": "wrong"}, false)
	r.shown(true)
	if !hosttest.Has(r.page(), "Mealie refused the token. Check it on the setup page.") {
		t.Errorf("401: %q", hosttest.Texts(r.page()))
	}
	if _, ok := r.block(scene.IDRetry); ok {
		t.Error("a refused token offers Retry")
	}

	noCard := map[string]any{"token": fakemealie.Token, "card": false}
	h := newRig(t, rigOpt{settings: noCard})
	h.a.applySettings(map[string]any{"address": h.srv.URL, "token": fakemealie.Token, "card": false}, false)
	h.fake.RedirectHTTPS(true)
	h.shown(true)
	if !hosttest.Has(h.page(), "Use the https address on the setup page.") {
		t.Errorf("https: %q", hosttest.Texts(h.page()))
	}
	for _, q := range h.fake.Log() {
		if q.TLS {
			t.Errorf("a request went to the https address: %v", q)
		}
	}
	if n := len(h.fake.Log()); n != 1 {
		t.Errorf("%d requests; the redirect was followed", n)
	}

	u := newRig(t, rigOpt{settings: noCard})
	u.a.applySettings(map[string]any{"address": u.srv.URL, "token": fakemealie.Token, "card": false}, false)
	u.fake.Flaky(1)
	u.shown(true)
	if _, ok := u.block(scene.IDRetry); !ok {
		t.Fatal("unreachable without Retry")
	}
	u.touch("retry")
	if !hosttest.Has(u.page(), "2 onions") {
		t.Error("Retry did not fetch again")
	}

	g := newRig(t, rigOpt{})
	g.shown(true)
	g.touch("view_plan")
	g.fake.Status("/api/recipes/tomato-soup", 404)
	g.touch("plan_6") // Today's lunch, Tomato soup (Mealie entry 6)
	if _, ok := g.block(scene.IDFinish); !ok || !hosttest.Has(g.page(), "This recipe is no longer in Mealie") {
		t.Fatalf("404: %q", hosttest.Texts(g.page()))
	}
	g.touch("finish")
	if g.a.Model().View() != model.Plan {
		t.Error("Back on the gone page did not go to Plan")
	}
}

func TestSettingsTest(t *testing.T) {
	r := newRig(t, rigOpt{})
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":"v1.9.0"}`))
	}))
	defer old.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	redirect := newRig(t, rigOpt{})
	redirect.fake.RedirectHTTPS(true)
	cases := []struct {
		name   string
		values map[string]any
		ok     bool
		want   string
	}{
		{"signed in", map[string]any{"address": r.srv.URL, "token": ""}, true, "Mealie 3.30.0, signed in"},
		{"refused", map[string]any{"address": r.srv.URL, "token": "bad"}, false, "reachable, but it refused the token"},
		{"not reachable", map[string]any{"address": gone.URL, "token": "x"}, false, "not reachable"},
		{"https", map[string]any{"address": redirect.srv.URL, "token": "x"}, false, "use the https address"},
		{"too old", map[string]any{"address": old.URL, "token": "x"}, false, "Mealie 1.9.0 is too old: this needs Mealie 2.0 or later"},
	}
	for i, c := range cases {
		start := time.Now()
		r.event(api.EventSettingsTest, api.SettingsTest{Call: uint64(100 + i), Values: c.values})
		r.drain()
		got := r.rec.Ops(api.OpSettingsReply)
		last := got[len(got)-1]
		if last.Call != uint64(100+i) || last.OK != c.ok || last.Text != c.want {
			t.Errorf("%s: %v %q", c.name, last.OK, last.Text)
		}
		if time.Since(start) > 10*time.Second {
			t.Errorf("%s: answered after 10 s", c.name)
		}
	}
	// No token saved and none given.
	n := newRig(t, rigOpt{settings: map[string]any{"address": "http://x"}})
	n.event(api.EventSettingsTest, api.SettingsTest{Call: 9, Values: map[string]any{"address": r.srv.URL, "token": ""}})
	n.drain()
	if got := n.rec.Ops(api.OpSettingsReply); len(got) != 1 || got[0].Text != "Mealie 3.30.0, reachable: add a token" {
		t.Errorf("no token: %v", got)
	}
}

func TestEntities(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	sets := func() map[string]any {
		out := map[string]any{}
		for _, c := range r.rec.Ops(api.OpEntitySet) {
			out[c.ID] = c.State
		}
		return out
	}
	if s := sets(); s["keep_awake"] != true || s["shopping_list"] != "Weekly" {
		t.Fatalf("entities %v", s)
	}
	r.event(api.EventEntityCommand, api.EntityCommand{ID: "keep_awake", State: false})
	if s := sets(); s["keep_awake"] != false {
		t.Fatalf("the switch was not set off: %v", s)
	}
	b, err := os.ReadFile(filepath.Join(r.dir, "prefs.json"))
	if err != nil || !strings.Contains(string(b), `"keep_awake":false`) {
		t.Fatalf("prefs.json %s %v", b, err)
	}
	r.touch("list_next")
	if s := sets(); s["shopping_list"] != "Party" {
		t.Errorf("the sensor did not follow the list: %v", s)
	}
	// A reconnection sets both again, the switch as Home Assistant left it.
	r.rec.Reset()
	r.a.Connect(r.rec, api.Welcome{API: 1, Settings: map[string]any{"address": r.srv.URL, "token": fakemealie.Token, "keep_awake": true},
		Device: api.Device{Family: "show", Width: 1280, Height: 800, Language: "en"}})
	r.drain()
	if s := sets(); s["keep_awake"] != false || s["shopping_list"] != "Party" {
		t.Errorf("after hello: %v", s)
	}
	// A new prefs file is read by a new add-on.
	a2 := New(Options{StateDir: r.dir})
	if a2.prefs.KeepAwake == nil || *a2.prefs.KeepAwake {
		t.Error("prefs.json is not read back")
	}
	// The setting changed on the setup page wins and is kept.
	r.event(api.EventSettings, api.Values{Values: map[string]any{"address": r.srv.URL, "token": fakemealie.Token, "keep_awake": false}})
	r.event(api.EventSettings, api.Values{Values: map[string]any{"address": r.srv.URL, "token": fakemealie.Token, "keep_awake": true}})
	if s := sets(); s["keep_awake"] != true {
		t.Errorf("the setting did not win: %v", s)
	}
}

func TestImages(t *testing.T) {
	// A week of twelve recipes: more thumbnails than the six held.
	day := func(i int) string { return parity.Today.AddDate(0, 0, i).Format("2006-01-02") }
	var es []string
	for d := range 3 {
		for k, kind := range []string{"breakfast", "lunch", "dinner", "dessert"} {
			n := d*4 + k
			es = append(es, entry(n+1, day(d), kind, fmt.Sprintf("r%d", n), fmt.Sprintf("Recipe %d", n)))
		}
	}
	es = append(es, entry(50, day(3), "dinner", "r50", "Recipe 50"))
	r := newRig(t, rigOpt{fixtures: fixturesWith(t, map[string]string{"mealplans.json": planOf(es...)})})
	r.shown(true)
	r.touch("view_plan")
	held := func() int {
		n := 0
		for name := range r.rec.Images() {
			if strings.HasPrefix(name, "t_") {
				n++
			}
		}
		return n
	}
	if n := held(); n != 6 {
		t.Fatalf("%d thumbnails held, want 6", n)
	}
	for _, c := range r.rec.Ops(api.OpImagePut) {
		if strings.HasPrefix(c.Text, "refused") || c.Bytes > api.MaxImage {
			t.Errorf("put %v", c)
		}
	}
	rows := 0
	p := r.page()
	for _, e := range r.a.Model().PlanEntries() {
		if b, ok := p.Find(scene.PlanID(e.Key)); ok && len(b.Children) > 0 &&
			b.Children[0].Type == api.BlockImage && strings.HasPrefix(b.Children[0].Name, "t_") {
			rows++
		}
	}
	if rows != 6 {
		t.Errorf("%d rows show a thumbnail", rows)
	}
	for range 2 {
		r.clk.Add(time.Second)
		r.a.HandleScreen(api.ScreenEvent{Event: api.EventSwipe, Swipe: api.SwipeEvent{Direction: api.SwipeLeft}})
		r.drain()
		if n := held(); n > 6 {
			t.Fatalf("%d thumbnails held after a swipe", n)
		}
	}
	if len(r.rec.Ops(api.OpImageDrop)) == 0 {
		t.Error("no thumbnail was let go")
	}

	// The photo: put on Cooking, let go 10 s after the page left it.
	q := newRig(t, rigOpt{})
	q.shown(true)
	q.cmd("show", `{"page":"recipe","recipe":"lentil-curry"}`)
	if _, ok := q.rec.Images()[scene.PhotoName]; !ok {
		t.Fatal("no photo put")
	}
	qp := q.page()
	found := false
	for _, n := range qp.Images() {
		found = found || n == scene.PhotoName
	}
	if !found {
		t.Error("the page does not show the photo")
	}
	q.touch("view_plan")
	q.clk.Add(8 * time.Second)
	q.a.Tick()
	if len(q.rec.Ops(api.OpImageDrop)) != 0 {
		t.Error("the photo went before 10 s")
	}
	q.clk.Add(2 * time.Second)
	q.a.Tick()
	if d := q.rec.Ops(api.OpImageDrop); len(d) != 1 || d[0].Name != scene.PhotoName {
		t.Errorf("drops %v", d)
	}
}

func TestAwakeHolds(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	holds := r.rec.Ops(api.OpAwakeHold)
	if len(holds) != 1 || holds[0].D != 30*time.Minute {
		t.Fatalf("holds %v", holds)
	}
	r.clk.Add(24 * time.Minute)
	r.a.Tick()
	if len(r.rec.Ops(api.OpAwakeRenew)) != 0 {
		t.Fatal("renewed before 25 min")
	}
	r.clk.Add(time.Minute)
	r.a.Tick()
	if len(r.rec.Ops(api.OpAwakeRenew)) != 1 {
		t.Fatal("not renewed at 25 min")
	}
	// 3 h after the last touch or step command: let go.
	r.cmd("step", `{"step":"next"}`)
	for range 7 {
		r.clk.Add(25 * time.Minute)
		r.a.Tick()
	}
	if len(r.rec.Ops(api.OpAwakeRelease)) != 0 {
		t.Fatal("let go within 3 h of a step command")
	}
	r.clk.Add(10 * time.Minute)
	r.a.Tick()
	if len(r.rec.Ops(api.OpAwakeRelease)) != 1 {
		t.Fatal("held past 3 h")
	}
	// A touch holds again; Finish lets go.
	r.touch("next")
	if len(r.rec.Ops(api.OpAwakeHold)) != 2 {
		t.Fatal("a touch did not hold again")
	}
	r.touch("next")
	r.touch("next") // the last step: Finish
	if r.a.Model().View() != model.Plan || len(r.rec.Ops(api.OpAwakeRelease)) != 2 {
		t.Errorf("Finish: view %s, releases %d", r.a.Model().View(), len(r.rec.Ops(api.OpAwakeRelease)))
	}
	// keep_awake off: no hold.
	k := newRig(t, rigOpt{settings: map[string]any{"address": "x", "token": fakemealie.Token}})
	k.a.applySettings(map[string]any{"address": k.srv.URL, "token": fakemealie.Token, "keep_awake": false}, false)
	k.shown(true)
	k.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	if len(k.rec.Ops(api.OpAwakeHold)) != 0 {
		t.Error("held with keep-awake off")
	}
}

// screen.open goes out only in answer to somebody: a command or a tap, within 5 s of it, and only
// after a page has been set.
func TestScreenOpenOnlyWhenAsked(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	for range 5 {
		r.clk.Add(time.Minute)
		r.a.Tick()
		r.drain()
	}
	r.shown(false)
	r.clk.Add(time.Hour)
	r.a.Tick()
	if n := len(r.rec.Ops(api.OpScreenOpen)); n != 0 {
		t.Fatalf("%d opens with nobody asking", n)
	}
	r.cmd("show", `{"page":"plan"}`)
	r.cmd("show", `{"page":"today"}`)
	r.shown(true)
	r.cmd("step", `{"step":"next"}`)
	r.clk.Add(10 * time.Minute)
	r.a.Tick()
	r.drain()
	calls := r.rec.Calls()
	setSeen := false
	opens := 0
	for _, c := range calls {
		switch c.Op {
		case api.OpSceneSet:
			setSeen = setSeen || c.On == api.OnPage
		case api.OpScreenOpen:
			opens++
			if !setSeen {
				t.Error("screen.open before any page was set")
			}
			asked := false
			for _, p := range r.person {
				if d := c.At.Sub(p); d >= 0 && d <= api.ScreenOpenWindow {
					asked = true
				}
			}
			if !asked {
				t.Errorf("screen.open at %s with nobody asking within 5 s", c.At)
			}
		}
	}
	// The two shows open the page; the step finds it in view and held awake, so it opens nothing.
	if opens != 2 {
		t.Errorf("%d opens for 2 shows and a step on the page in view", opens)
	}
}

func TestCardOverTheClock(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.drain()
	c, ok := r.rec.Card()
	if !ok || !hosttest.Has(c, "Tonight: Lentil curry") {
		t.Fatalf("card %v %q", ok, hosttest.Texts(c))
	}
	// Swiped away, it stays away while it says the same; a change sets it again.
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventScreenState, State: api.ScreenStateEvent{On: api.OnCard, Dismissed: true}})
	sets := len(r.rec.Ops(api.OpSceneSet))
	r.a.Tick()
	r.drain()
	if len(r.rec.Ops(api.OpSceneSet)) != sets {
		t.Error("a dismissed card was set again unchanged")
	}
	r.shown(true) // the shopping list is read: the card gains "5 to buy"
	if c, _ := r.rec.Card(); !hosttest.Has(c, "5 to buy") {
		t.Errorf("the changed card was not set again: %q", hosttest.Texts(c))
	}
	r.event(api.EventSettings, api.Values{Values: map[string]any{"address": r.srv.URL, "token": fakemealie.Token, "card": false}})
	r.drain()
	if _, ok := r.rec.Card(); ok || len(r.rec.Ops(api.OpCardClear)) != 1 {
		t.Error("the card stayed with the setting off")
	}
}

// On a daemon with the line card (an unstamped build) the card goes as one line, patched in its form; on a
// release, which has no line card yet, as the card. One that refuses the form although its welcome did
// not say so gets the card at once, and from then on.
func TestCardAsALine(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.drain()
	c, ok := r.rec.Card()
	if !ok || r.rec.CardForm() != api.FormLine || c.Type != api.BlockRow || !hosttest.Has(c, "Tonight: Lentil curry") {
		t.Fatalf("card %v in %q: %+v", ok, r.rec.CardForm(), c)
	}
	r.shown(true) // the shopping list is read: the line gains "5 to buy"
	if c, _ := r.rec.Card(); !hosttest.Has(c, "5 to buy") || r.rec.CardForm() != api.FormLine {
		t.Errorf("the changed line: %q in %q", hosttest.Texts(c), r.rec.CardForm())
	}

	rel := newRig(t, rigOpt{version: "v1.6.62"})
	rel.drain()
	if c, ok := rel.rec.Card(); !ok || rel.rec.CardForm() != "" || c.Type != api.BlockColumn {
		t.Errorf("a release's card %v in %q: %+v", ok, rel.rec.CardForm(), c)
	}

	old := newRig(t, rigOpt{noLine: true})
	old.drain()
	c, ok = old.rec.Card()
	if !ok || old.rec.CardForm() != "" || c.Type != api.BlockColumn || !hosttest.Has(c, "Tonight: Lentil curry") {
		t.Fatalf("after a refused line: card %v in %q: %+v", ok, old.rec.CardForm(), c)
	}
	refused := func() int {
		n := 0
		for _, call := range old.rec.Calls() {
			if call.Op == api.OpSceneSet && call.Text == "refused: form" {
				n++
			}
		}
		return n
	}
	before := refused()
	old.shown(true)
	if refused() != before || before != 1 {
		t.Errorf("%d refused lines, then %d: a line was sent again after the device refused one", before, refused())
	}
	if c, _ := old.rec.Card(); !hosttest.Has(c, "5 to buy") || c.Type != api.BlockColumn {
		t.Errorf("the card after a refused line: %+v", c)
	}
}

// The card is up only in its hours, read in the time_zone setting's zone: by default from 12:00 to
// 22:00, the afternoon and the evening. Outside them it is taken off the clock and nothing is set; at
// 12:00 it is set, at 22:00 taken off, and one swiped away in the evening is back the next afternoon.
func TestCardHours(t *testing.T) {
	r := newRig(t, rigOpt{settings: map[string]any{"address": "", "token": ""}}) // set below, in Berlin
	r.event(api.EventSettings, api.Values{Values: map[string]any{"address": r.srv.URL, "token": fakemealie.Token,
		"card": true, "time_zone": "Europe/Berlin"}})
	r.drain()
	// 09:30 UTC is 10:30 in Berlin: before the card's hours.
	if _, ok := r.rec.Card(); ok || len(r.rec.Ops(api.OpSceneSet)) == 0 {
		t.Fatal("a card up in the morning")
	}
	for _, c := range r.rec.Ops(api.OpSceneSet) {
		if c.On == api.OnCard {
			t.Fatal("a card set before its hours")
		}
	}
	r.clk.Add(time.Hour + 29*time.Minute) // 11:59 in Berlin
	r.a.Tick()
	r.drain()
	if _, ok := r.rec.Card(); ok {
		t.Fatal("a card up at 11:59")
	}
	r.clk.Add(time.Minute) // 12:00
	r.a.Tick()
	r.drain()
	if c, ok := r.rec.Card(); !ok || r.rec.CardForm() != api.FormLine || !hosttest.Has(c, "Tonight: Lentil curry") {
		t.Fatalf("no line at 12:00: %v %q", ok, hosttest.Texts(c))
	}
	r.clk.Add(10 * time.Hour) // 22:00
	r.a.Tick()
	r.drain()
	if _, ok := r.rec.Card(); ok || len(r.rec.Ops(api.OpCardClear)) != 1 {
		t.Fatalf("the card is still up at 22:00 (%d clears)", len(r.rec.Ops(api.OpCardClear)))
	}

	// Swiped away at 21:00 the next evening: off at 22:00, back the afternoon after.
	r.clk.Add(23 * time.Hour) // 21:00
	r.a.Tick()
	r.drain()
	if _, ok := r.rec.Card(); !ok {
		t.Fatal("no card at 21:00")
	}
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventScreenState, State: api.ScreenStateEvent{On: api.OnCard, Dismissed: true}})
	r.clk.Add(time.Hour) // 22:00
	r.a.Tick()
	r.drain()
	r.clk.Add(14 * time.Hour) // 12:00
	r.a.Tick()
	r.drain()
	if _, ok := r.rec.Card(); !ok {
		t.Error("a card swiped away last evening is not back in the afternoon")
	}

	// The hours as set: 6 to 9 is the morning only, 12:00 is off; the same hour twice is all day.
	r.event(api.EventSettings, api.Values{Values: map[string]any{"address": r.srv.URL, "token": fakemealie.Token,
		"card": true, "time_zone": "Europe/Berlin", "card_from": 6.0, "card_until": 9.0}})
	r.drain()
	if _, ok := r.rec.Card(); ok {
		t.Error("the card is up at 12:00 with hours 6 to 9")
	}
	r.event(api.EventSettings, api.Values{Values: map[string]any{"address": r.srv.URL, "token": fakemealie.Token,
		"card": true, "time_zone": "Europe/Berlin", "card_from": 5.0, "card_until": 5.0}})
	r.drain()
	if _, ok := r.rec.Card(); !ok {
		t.Error("no card with the same hour twice (all day)")
	}
}

func TestStepAnswerLength(t *testing.T) {
	long := strings.Repeat("Stir the pot \"slowly\" & watch it. ", 80)
	out := stepJSON(StepAnswer{Step: 1, Of: 9, Text: long})
	if n := len([]rune(out)); n > api.MaxAnswer {
		t.Fatalf("%d characters", n)
	}
	var back StepAnswer
	if err := json.Unmarshal([]byte(out), &back); err != nil || back.Step != 1 || !strings.HasSuffix(back.Text, "…") {
		t.Errorf("%v %+v", err, back)
	}
	if compact(ShowAnswer{Page: "plan"}) != `{"page":"plan","title":""}` {
		t.Error(compact(ShowAnswer{Page: "plan"}))
	}
}

// A recipe whose name is longer than an answer holds: the page opens and the reply is the name cut,
// not one the daemon refuses as too large.
func TestShowAnswerLength(t *testing.T) {
	long := strings.Repeat("Grandma's \"best\" & only pancakes ", 60)
	recipe, _ := parity.Read("recipe-pancakes.json")
	name, _ := json.Marshal(long)
	named := strings.Replace(string(recipe), `"name": "Pancakes"`, `"name": `+string(name), 1)
	r := newRig(t, rigOpt{fixtures: fixturesWith(t, map[string]string{"recipe-pancakes.json": named})})
	r.shown(true)
	c := r.cmd("show", `{"page":"recipe","recipe":"pancakes"}`)
	if !c.OK || strings.HasPrefix(c.Text, "refused") {
		t.Fatalf("reply %+v", c)
	}
	if n := len([]rune(c.Text)); n > api.MaxAnswer {
		t.Fatalf("%d characters", n)
	}
	var back ShowAnswer
	if err := json.Unmarshal([]byte(c.Text), &back); err != nil || back.Page != "cooking" ||
		!strings.HasPrefix(back.Title, "Grandma's") || !strings.HasSuffix(back.Title, "…") {
		t.Errorf("%v %+v", err, back)
	}
	if r.a.Model().View() != model.Cooking {
		t.Error("the page did not open on the recipe")
	}
}

func TestSwipesAndBack(t *testing.T) {
	r := newRig(t, rigOpt{w: 960, h: 480})
	r.shown(true)
	swipe := func(d string) {
		r.clk.Add(time.Second)
		r.a.HandleScreen(api.ScreenEvent{Event: api.EventSwipe, Swipe: api.SwipeEvent{Direction: d}})
		r.drain()
	}
	back := func() {
		r.clk.Add(time.Second)
		r.a.HandleScreen(api.ScreenEvent{Event: api.EventBack})
		r.drain()
	}
	r.touch("view_plan")
	swipe(api.SwipeLeft)
	if !hosttest.Has(r.page(), "Thu 26") || hosttest.Has(r.page(), "Today") {
		t.Errorf("after a swipe left: %q", hosttest.Texts(r.page()))
	}
	swipe(api.SwipeRight)
	swipe(api.SwipeRight)
	if !hosttest.Has(r.page(), "This week") {
		t.Errorf("two swipes right: %q", hosttest.Texts(r.page()))
	}
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	swipe(api.SwipeLeft)
	swipe(api.SwipeLeft)
	swipe(api.SwipeLeft)
	swipe(api.SwipeLeft)
	if c := r.a.Model().Open(); c == nil || c.Step() != 3 || r.a.Model().View() != model.Cooking {
		t.Fatal("a swipe left finished the recipe or did not turn the page")
	}
	swipe(api.SwipeRight)
	if r.a.Model().Open().Step() != 2 {
		t.Error("a swipe right did not go back")
	}
	back()
	back()
	if r.a.Model().Open().Step() != 0 {
		t.Error("back did not step back")
	}
	back()
	if r.a.Model().View() != model.Plan {
		t.Error("back on the overview did not go to Plan")
	}
	back()
	if len(r.rec.Ops(api.OpScreenClose)) != 1 {
		t.Error("back on Plan did not put the page away")
	}
	// The servings: + from 4 is 5, and the words patched to say so.
	r.touch("view_cooking")
	r.step(1)
	if st, _ := r.block(scene.IDServings); st.Value == nil || *st.Value != 5 || st.Unit != "servings" || r.a.Model().Open().Scale() != 1.25 {
		t.Errorf("servings %+v, scale %v", st, r.a.Model().Open().Scale())
	}
	// Debounce: a second tap on the step page's moves within 250 ms is ignored.
	r.touch(scene.IDNext)
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: scene.IDNext, On: api.OnPage}})
	r.drain()
	if n := r.a.Model().Open().Step(); n != 1 {
		t.Errorf("a wet finger's second tap counted: step %d", n)
	}
}

// The servings stepper, small (a chip's height): each change one step, quick ones all counted, held to
// the recipe's range at both ends, where the device draws − or + faint and sends nothing.
func TestServingsStepper(t *testing.T) {
	r := newRig(t, rigOpt{})
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	servings := func() string {
		t.Helper()
		b, ok := r.block(scene.IDServings)
		if !ok || b.Type != api.BlockStepper || b.Value == nil {
			t.Fatalf("no servings stepper: %+v", b)
		}
		return strconv.FormatFloat(*b.Value, 'f', -1, 64) + " " + b.Unit
	}
	if w := servings(); w != "4 servings" {
		t.Fatalf("start %q", w)
	}
	if b, _ := r.block(scene.IDServings); b.Size != api.SizeSmall || b.Label != "" {
		t.Errorf("the stepper is %+v, want a small one with no label", b)
	}
	// Three quick changes up, none debounced.
	r.clk.Add(time.Second)
	for v := 5.0; v <= 7; v++ {
		r.rec.Changed(scene.IDServings, v)
		r.a.HandleScreen(api.ScreenEvent{Event: api.EventChange, Change: api.ChangeEvent{ID: scene.IDServings, On: api.OnPage, Value: v}})
	}
	r.drain()
	if w := servings(); w != "7 servings" {
		t.Errorf("after three quick + %q", w)
	}
	// Down to the least (one serving: "1 serving"), and past it nothing.
	for range 10 {
		r.step(-1)
	}
	if w, s := servings(), r.a.Model().Open().Scale(); w != "1 serving" || s != 0.25 {
		t.Errorf("at the least %q scale %v", w, s)
	}
	// Up to the most (four times the recipe: 16), and past it nothing.
	for range 20 {
		r.step(1)
	}
	if w, s := servings(), r.a.Model().Open().Scale(); w != "16 servings" || s != 4 {
		t.Errorf("at the most %q scale %v", w, s)
	}
	// The amounts follow: 2 onions at 4 servings are 8 at 16.
	if !hosttest.Has(r.page(), "8 onions") {
		t.Errorf("scaled lines %q", hosttest.Texts(r.page()))
	}
	if err := api.ValidScene(api.OnPage, r.page(), nil); err != nil {
		t.Error(err)
	}
	// A change on the card, or of another id, is not the servings'.
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventChange, Change: api.ChangeEvent{ID: scene.IDServings, On: api.OnCard, Value: 15.0}})
	r.a.HandleScreen(api.ScreenEvent{Event: api.EventChange, Change: api.ChangeEvent{ID: "next", On: api.OnPage, Value: 15.0}})
	r.drain()
	if w := servings(); w != "16 servings" {
		t.Errorf("a change not the servings' moved them: %q", w)
	}
}

// A servings tap on the step page changes the ingredient list as a patch, never a new scene.set: a new
// scene puts every list's scroll back at the top, so the step's words and the ingredients would jump.
func TestServingsTapKeepsScrolls(t *testing.T) {
	for _, step := range []int{0, 1} {
		r := newRig(t, rigOpt{})
		r.shown(true)
		r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
		for range step {
			r.touch(scene.IDNext)
		}
		before := len(r.rec.Calls())
		r.step(1)
		sets, patches := 0, 0
		for _, c := range r.rec.Calls()[before:] {
			switch c.Op {
			case api.OpSceneSet:
				if c.On == api.OnPage {
					sets++
				}
			case api.OpScenePatch:
				if c.On == api.OnPage {
					patches++
				}
			}
		}
		if sets != 0 || patches == 0 {
			t.Errorf("step %d: a servings tap sent %d scene.set and %d scene.patch, want only patches", step, sets, patches)
		}
	}
}
