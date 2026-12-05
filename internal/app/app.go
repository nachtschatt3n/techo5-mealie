// Package app is the Meals add-on's effects: the event loop over the daemon's events, the fetches and
// the writes to Mealie, the commands, the settings and entities, the timers, the awake holds and the
// images. It talks to the daemon through Host, which *addonapi.Client satisfies, so its tests record
// what it asks for instead.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/layout"
	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
	"github.com/nachtschatt3n/techo5-mealie/internal/text"
)

// Host is what the add-on asks of the daemon.
type Host interface {
	SetScene(ctx context.Context, on string, root api.Block) error
	SetCardForm(ctx context.Context, form string, root api.Block) error
	PatchScene(ctx context.Context, on, id string, with api.Block) error
	ClearCard(ctx context.Context) error
	OpenScreen(ctx context.Context) error
	CloseScreen(ctx context.Context) error
	StartTimer(ctx context.Context, name string, d time.Duration) (string, error)
	Timers(ctx context.Context) ([]api.Timer, error)
	HoldAwake(ctx context.Context, d time.Duration) (api.Awake, error)
	RenewAwake(ctx context.Context, handle string, d time.Duration) (api.Awake, error)
	ReleaseAwake(ctx context.Context, handle string) error
	ReplyCommand(ctx context.Context, call uint64, ok bool, text string) error
	ReplyTest(ctx context.Context, call uint64, ok bool, text string) error
	SetEntity(ctx context.Context, id string, state any) error
	PutImage(ctx context.Context, name string, b []byte) (api.ImageBudget, error)
	DropImage(ctx context.Context, name string) (api.ImageBudget, error)
}

var _ Host = (*api.Client)(nil)

// The native error strings, byte for byte (meals_actions.go).
const (
	ErrNotSetUp  = "mealie: Mealie is not set up on this device"
	ErrNeedsName = "mealie: page=recipe needs a recipe"
	ErrNoToday   = "mealie: could not read today's meal plan from Mealie"
	ErrNotCooked = "mealie: nothing is being cooked on this device"
	ErrNoTimer   = "mealie: this step has no timer"
	ErrRunning   = "mealie: this step's timer is already running"
)

// Options are an App's.
type Options struct {
	// Now is the clock (time.Now when nil); Loc the device's zone (time.Local when nil).
	Now func() time.Time
	Loc *time.Location
	// StateDir is where prefs.json is kept ("" keeps nothing).
	StateDir string
	// CommandWait is how long a command waits for Mealie: under the 4 s the daemon gives a reply.
	CommandWait time.Duration
	// ImageWait is how long one try at a picture may take, its turn included (15 s).
	ImageWait time.Duration
	Log       *slog.Logger
}

// App is the add-on.
type App struct {
	opt Options
	// devLoc is the zone the add-on started with (the device's, or UTC where its zone file cannot be
	// read); the time_zone setting overrides it.
	devLoc *time.Location
	m      *model.Model
	host   Host
	lang   string
	// tag is the screen's language as the welcome gave it, region and all, for the clock setting's auto.
	tag string
	// screen is whether the device has the add-on's page (a Show); a Spot or a Dot has none.
	screen bool
	// feat is what the connected daemon's API takes beyond the oldest release this add-on runs on
	// (scene.FeaturesFor its welcome's version), narrowed when it refuses a section color or a list's
	// spacing anyway.
	feat scene.Features

	results chan func()
	pending atomic.Int64

	// conn counts the connections served: what was started on one and lands on the next (a command's
	// answer) is dropped, as its call ids and its page are the old daemon's.
	conn int
	// nav counts the moves made to another page: each show command, and each tap or back gesture that
	// switches the view or opens a recipe. A show that lands after a later one has moved the page answers
	// but leaves the page where the later one put it.
	nav           int
	page, card    *api.Block
	cardDismissed bool
	// cardHours is whether the card's hours (card_from, card_until) were open at the last render, for the
	// log line when they open or close; nil until the first render of a connection.
	cardHours      *bool
	awake          string
	awakeAt        time.Time
	stepOpenAt     time.Time         // the last screen.open a step command made
	thumbs         map[string]*thumb // by address
	photoURL       string            // the address of the photo put
	photoFailed    string            // the address of a photo that could not be put
	photoFailedAt  time.Time         // when it failed: it is tried again after ThumbRetry
	photoBusy      bool
	photoUnwanted  time.Time
	entities       map[string]any
	prefs          prefs
	settingKeep    *bool
	settingsLoaded bool
	// imageSlot holds the one picture fetched and decoded at a time (image).
	imageSlot chan struct{}
	// refusals is the last reason a page or card was not set, by where (refused).
	refusals map[string]string
}

type thumb struct {
	name   string
	held   bool
	busy   bool
	failed time.Time
	used   time.Time
}

// New is an add-on with nothing set up yet; Connect gives it the daemon.
func New(opt Options) *App {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Loc == nil {
		opt.Loc = time.Local
	}
	if opt.CommandWait == 0 {
		opt.CommandWait = 3500 * time.Millisecond
	}
	if opt.ImageWait == 0 {
		opt.ImageWait = 15 * time.Second
	}
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	a := &App{opt: opt, results: make(chan func(), 64), thumbs: map[string]*thumb{}, entities: map[string]any{}, lang: "en",
		imageSlot: make(chan struct{}, 1), refusals: map[string]string{}}
	a.devLoc = opt.Loc
	a.m = model.New(opt.Now, opt.Loc, layout.Of(0, 0))
	a.prefs = loadPrefs(opt.StateDir)
	return a
}

// Model is the add-on's state, for tests.
func (a *App) Model() *model.Model { return a.m }

func (a *App) now() time.Time { return a.opt.Now() }

func (a *App) ctx(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// Connect takes a connection's welcome: the device, the language and the settings. On a reconnection
// what the daemon forgot (the scenes, the images, the entities' states, a hold) is set again, and the
// page is not in view: the daemon put it away when the last connection ended, without a screen.state
// (addon-api.md "What stays"), until somebody opens it again.
func (a *App) Connect(host Host, w api.Welcome) {
	a.conn++
	a.host = host
	a.m.SetShown(false)
	a.lang = text.Lang(w.Device.Language)
	a.tag = w.Device.Language
	a.screen = w.Device.Family == "" || w.Device.Family == "show"
	a.feat = scene.FeaturesFor(w.Device.Version)
	a.opt.Log.Info("mealie: connected", "device_version", w.Device.Version, "section_colors", a.feat.SectionColors,
		"list_spacing", a.feat.ListSpacing, "bar_chips", a.feat.BarChips, "center_labels", a.feat.CenterLabels,
		"dots", a.feat.Dots, "small_stepper", a.feat.SmallStepper, "card_line", a.feat.CardLine)
	a.m.Layout = layout.Of(w.Device.Width, w.Device.Height)
	a.page, a.card, a.cardDismissed, a.cardHours = nil, nil, false, nil
	a.awake = ""
	for url, t := range a.thumbs {
		if t.held {
			a.m.SetThumb(url, "")
		}
	}
	a.thumbs = map[string]*thumb{}
	a.photoURL, a.photoFailed, a.photoFailedAt = "", "", time.Time{}
	a.m.SetPhoto("")
	a.entities = map[string]any{}
	a.reconcileTimers()
	a.applySettings(w.Settings, true)
	a.settle()
}

// Run serves one connection until it ends or ctx is done.
func (a *App) Run(ctx context.Context, host Host, w api.Welcome, events <-chan api.Event, screen <-chan api.ScreenEvent, done <-chan struct{}) error {
	a.Connect(host, w)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return nil
		case ev, ok := <-events:
			if !ok {
				return nil
			}
			a.HandleEvent(ev)
		case ev, ok := <-screen:
			if !ok {
				return nil
			}
			a.HandleScreen(ev)
		case fn := <-a.results:
			fn()
			a.pending.Add(-1)
			a.settle()
		case <-tick.C:
			a.Tick()
		}
	}
}

// Tick is the clock moving: things expire, fetches fall due, holds are renewed.
func (a *App) Tick() {
	a.m.Tick()
	a.settle()
}

// go runs work off the loop and has done run on it with the result.
func (a *App) spawn(work func() func()) {
	a.pending.Add(1)
	go func() { a.results <- work() }()
}

// spawnFor is spawn for work a command or a settings test started on connection conn: what it hands
// back is dropped when that connection has ended meanwhile. Its reply would go to a daemon that never
// asked (a call id it may have given another request since), and what it would do to the page (a recipe
// opened, the view changed) is a command the new connection did not get.
func (a *App) spawnFor(conn int, work func() func()) {
	a.spawn(func() func() {
		done := work()
		return func() {
			if conn == a.conn {
				done()
			}
		}
	})
}

// Drain runs what work off the loop hands back until none is left or timeout passes, for tests and
// scenedump. It reports whether everything finished.
func (a *App) Drain(timeout time.Duration) bool {
	deadline := time.After(timeout)
	for {
		select {
		case fn := <-a.results:
			fn()
			a.pending.Add(-1)
			a.settle()
			continue
		default:
		}
		if a.pending.Load() == 0 {
			return true
		}
		select {
		case fn := <-a.results:
			fn()
			a.pending.Add(-1)
			a.settle()
		case <-deadline:
			return false
		}
	}
}

// settle starts what is due and draws what changed.
func (a *App) settle() {
	if a.host == nil {
		return
	}
	for _, f := range a.m.Due() {
		a.fetch(f)
	}
	if w, ok := a.m.NextWrite(); ok {
		a.write(w)
	}
	a.syncImages()
	a.syncAwake()
	a.syncEntities()
	a.render()
}

// fetch reads what f asks for off the loop.
func (a *App) fetch(f model.Fetch) {
	a.spawn(func() func() {
		ctx, cancel := a.ctx(30 * time.Second)
		defer cancel()
		switch f.Kind {
		case model.FetchShopping:
			lists, err := f.Client.Lists(ctx)
			var list mealie.List
			if err == nil {
				if pick, ok := model.ChooseList(lists, f.Pick); ok {
					list, err = f.Client.List(ctx, pick.ID)
				}
			}
			return func() { a.m.ShoppingDone(f, lists, list, err) }
		case model.FetchPlan:
			entries, err := f.Client.Plan(ctx, f.From, f.To, true)
			return func() { a.m.PlanDone(f, entries, err) }
		default:
			r, err := f.Client.Recipe(ctx, f.Slug)
			return func() { a.m.RecipeDone(f, r, err) }
		}
	})
}

// write sends one check to Mealie, the item as fetched with only checked changed.
func (a *App) write(w model.Write) {
	a.spawn(func() func() {
		ctx, cancel := a.ctx(15 * time.Second)
		defer cancel()
		err := w.Client.SetChecked(ctx, w.Item, w.Checked)
		if err != nil {
			a.opt.Log.Warn("mealie: a check could not be saved", "kind", model.ProblemOf(err))
		}
		return func() { a.m.WriteDone(w, err) }
	})
}

// render sets or patches the page and the card to what the model is now.
func (a *App) render() {
	if !a.screen || a.host == nil {
		return
	}
	snap := a.m.Snapshot(text.T(a.lang, "meals_shopping_list"))
	pageFor := func() api.Block { return scene.Adapt(scene.PageFor(snap, a.lang, a.feat), a.feat) }
	page := pageFor()
	if err := scene.Check(api.OnPage, page); err != nil {
		a.refused(api.OnPage, "mealie: a page the device would refuse, the last kept", err)
	} else {
		a.send(api.OnPage, &a.page, page, pageFor)
	}
	cfg := a.m.Config()
	// The card as one line by the clock on a daemon that takes it, else the card; built again for a.feat
	// when a refusal narrows it (a line refused is the card at once).
	var ok bool
	cardFor := func() api.Block {
		var built api.Block
		if a.feat.CardLine {
			built, ok = scene.CardLine(snap, a.lang)
		} else {
			built, ok = scene.Card(snap, a.lang)
		}
		return scene.Adapt(built, a.feat)
	}
	card := cardFor()
	hours := a.cardHoursOpen(cfg)
	switch {
	case !cfg.Card || !ok || !hours:
		// Off, nothing to say, or outside its hours: taken off the clock. Come its hours again, it is set
		// anew, so a card swiped away last evening is back the next afternoon.
		if a.card != nil {
			ctx, cancel := a.ctx(2 * time.Second)
			_ = a.host.ClearCard(ctx)
			cancel()
			a.card = nil
		}
	case a.cardDismissed && a.card != nil && reflect.DeepEqual(*a.card, card):
		// Swiped away: it comes back only when what it says changes (tomorrow's dinner, the count).
	case scene.CheckCard(scene.CardForm(a.feat), card) != nil:
		a.refused(api.OnCard, "mealie: a card the device would refuse", scene.CheckCard(scene.CardForm(a.feat), card))
	default:
		a.send(api.OnCard, &a.card, card, cardFor)
	}
}

// cardHoursOpen is whether the card's hours are open now, in the add-on's zone (the time_zone setting),
// and says in the log when that changes: at the first render of a connection, and when they open or
// close.
func (a *App) cardHoursOpen(cfg model.Config) bool {
	open := cfg.CardShownAt(a.now().In(a.opt.Loc))
	if cfg.Card && (a.cardHours == nil || *a.cardHours != open) {
		a.opt.Log.Info("mealie: the card's hours", "open", open, "from", fmt.Sprintf("%02d:00", cfg.CardFrom),
			"until", fmt.Sprintf("%02d:00", cfg.CardUntil), "zone", a.opt.Loc.String())
	}
	a.cardHours = &open
	return open
}

// send sets a scene, or patches it when only blocks with ids changed. rebuild builds it again for a.feat,
// after a refusal has narrowed them.
func (a *App) send(on string, last **api.Block, b api.Block, rebuild func() api.Block) {
	ctx, cancel := a.ctx(2 * time.Second)
	defer cancel()
	if *last != nil && !(on == api.OnCard && a.cardDismissed) {
		patches, ok := scene.Diff(**last, b)
		if ok {
			for _, p := range patches {
				if err := a.host.PatchScene(ctx, on, p.ID, p.Block); err != nil {
					a.opt.Log.Warn("mealie: a patch refused, set whole", "id", p.ID, "err", err)
					ok = false
					break
				}
			}
			if ok {
				*last = &b
				return
			}
		}
	}
	set := func(b api.Block) error {
		if on == api.OnCard && a.feat.CardLine {
			return a.host.SetCardForm(ctx, api.FormLine, b)
		}
		return a.host.SetScene(ctx, on, b)
	}
	err := set(b)
	// A daemon older than its welcome said (a development build says v0.0.0-dev and is sent everything) refuses
	// one thing it does not know at a time: each refusal narrows a.feat for the rest of the connection, and
	// the scene is built again for that and sent again, until it is taken or refused for something else.
	for err != nil && a.narrow(err) {
		b = rebuild()
		err = set(b)
	}
	if err != nil {
		a.refused(on, "mealie: a scene refused", err)
		return
	}
	delete(a.refusals, on)
	if on == api.OnCard {
		a.cardDismissed = false
	}
	*last = &b
}

// refused logs a scene that was not set, once for as long as the reason stays the same: the page is
// built again every second while a timer runs, and the log is on the device's flash.
func (a *App) refused(on, what string, err error) {
	if a.refusals[on] == err.Error() {
		return
	}
	a.refusals[on] = err.Error()
	a.opt.Log.Error(what, "on", on, "err", err)
}

// narrow drops from a.feat what err, a daemon's refusal of a scene, says it does not take, and says
// whether it dropped anything: false for a refusal of something else, or one already dropped.
func (a *App) narrow(err error) bool {
	switch {
	case scene.RefusedForForm(err) && a.feat.CardLine:
		// A daemon without the line card: the card it has always been from here on, sent at once.
		a.opt.Log.Warn("mealie: the device does not take a line card; drawing the card", "err", err)
		a.feat.CardLine = false
	case scene.RefusedForBar(err) && a.feat.BarChips:
		// A daemon without the name bar's chips: from here on the view chips lead the views' first rows
		// again (PageFor). The wide labels came after the bar's chips (#720's order), so a daemon without
		// these draws a wide chip's label from its start: Back, Next and Start go back to their own widths.
		a.opt.Log.Warn("mealie: the device does not take chips in the name bar; drawing them on the page", "err", err)
		a.feat.BarChips, a.feat.CenterLabels = false, false
	case scene.RefusedForDots(err) && a.feat.Dots:
		// The same for the dots block: the step page's dots as chips again.
		a.opt.Log.Warn("mealie: the device does not take a dots block; drawing the page dots as chips", "err", err)
		a.feat.Dots = false
	case scene.RefusedForColor(err) && a.feat.SectionColors:
		a.opt.Log.Warn("mealie: the device does not take section colors; drawing without them", "err", err)
		a.feat.SectionColors = false
	case scene.RefusedForSpacing(err) && a.feat.ListSpacing:
		// A list's spacing (v1.6.60): from here on the lists at the daemon's own spacing, and the
		// checkboxes as box characters, which such a daemon draws a line tall.
		a.opt.Log.Warn("mealie: the device does not take a list's spacing; drawing without it", "err", err)
		a.feat.ListSpacing = false
	case scene.RefusedForStepperSize(err) && a.feat.SmallStepper:
		// The small stepper: from here on the servings at the default size, a button tall.
		a.opt.Log.Warn("mealie: the device does not take a small stepper; drawing it at its own size", "err", err)
		a.feat.SmallStepper = false
	default:
		return false
	}
	return true
}

// open brings the page up, in answer to somebody (a command or a tap).
func (a *App) open() {
	if !a.screen {
		return
	}
	a.render()
	ctx, cancel := a.ctx(2 * time.Second)
	defer cancel()
	if err := a.host.OpenScreen(ctx); err != nil {
		a.opt.Log.Info("mealie: the page was not brought up", "err", err)
	}
}

// HandleEvent is one of the daemon's events other than the screen's.
func (a *App) HandleEvent(ev api.Event) {
	switch ev.Event {
	case api.EventCommand:
		var c api.CommandEvent
		if err := ev.Decode(&c); err == nil {
			a.command(c)
		}
	case api.EventTimer:
		var t api.TimerEvent
		if err := ev.Decode(&t); err == nil {
			a.m.TimerEnded(t.ID)
		}
	case api.EventSettings:
		var v api.Values
		if err := ev.Decode(&v); err == nil {
			a.applySettings(v.Values, false)
		}
	case api.EventSettingsTest:
		var t api.SettingsTest
		if err := ev.Decode(&t); err == nil {
			a.test(t)
		}
	case api.EventEntityCommand:
		var c api.EntityCommand
		if err := ev.Decode(&c); err == nil {
			a.entityCommand(c)
		}
	case api.EventTouch, api.EventChange, api.EventSwipe, api.EventBack, api.EventScreenState:
		if se, ok := screenEvent(ev); ok {
			a.HandleScreen(se)
			return
		}
	}
	a.settle()
}

// screenEvent decodes a screen event that came on Events (a client that did not WatchScreen).
func screenEvent(ev api.Event) (api.ScreenEvent, bool) {
	se := api.ScreenEvent{Event: ev.Event}
	var err error
	switch ev.Event {
	case api.EventTouch:
		err = ev.Decode(&se.Touch)
	case api.EventChange:
		err = ev.Decode(&se.Change)
	case api.EventSwipe:
		err = ev.Decode(&se.Swipe)
	case api.EventScreenState:
		err = ev.Decode(&se.State)
	}
	return se, err == nil
}

// HandleScreen is a touch, a change, a swipe, the back gesture or the page coming and going.
func (a *App) HandleScreen(ev api.ScreenEvent) {
	switch ev.Event {
	case api.EventScreenState:
		if ev.State.On == api.OnCard {
			if ev.State.Dismissed {
				a.cardDismissed = true
			}
			break
		}
		a.m.SetShown(ev.State.Shown)
	case api.EventTouch:
		if ev.Touch.On == api.OnPage {
			a.touch(ev.Touch.ID)
		}
	case api.EventChange:
		if ev.Change.On == api.OnPage {
			a.change(ev.Change)
		}
	case api.EventSwipe:
		a.swipe(ev.Swipe.Direction)
	case api.EventBack:
		a.back()
	}
	a.settle()
}

// change is a tap that changed one of the page's blocks on the screen: the servings stepper (servings),
// or a dots block's dot, the page to go to. The host sends a dot only when it is not lit already, and
// shows it lit at once, so it is not debounced: a wet finger's second tap is on the dot it lit, and sends
// nothing, and one swallowed here would leave the host showing a page the cook is not on.
func (a *App) change(ev api.ChangeEvent) {
	if ev.ID == scene.IDServings {
		a.servings(ev)
		return
	}
	n, ok := ev.Number()
	if !ok {
		return
	}
	p, ok := scene.ChangeID(ev.ID, n)
	if !ok {
		return
	}
	a.m.Touched()
	if c := a.m.Open(); c != nil {
		c.Go(p.N)
	}
}

// touch is a tap on one of the page's blocks.
func (a *App) touch(id string) {
	p, ok := scene.ParseID(id)
	if !ok || p.Kind == scene.KindServings {
		return // the servings stepper sends change (App.change), never touch
	}
	key := id
	switch p.Kind {
	case scene.KindNext, scene.KindBack, scene.KindDot:
		key = model.Nav // the step page's moves share one debounce, a swipe's too
	}
	if a.m.Debounce(key) {
		return
	}
	a.m.Touched()
	m := a.m
	c := m.Open()
	switch p.Kind {
	case scene.KindView:
		a.nav++
		m.SetView(model.View(p.View))
	case scene.KindRetry:
		m.Retry()
	case scene.KindListNext:
		m.NextList()
	case scene.KindUndo:
		m.Undo()
	case scene.KindDoneFold:
		m.FoldDone()
	case scene.KindMore:
		m.ShowMore(p.N)
	case scene.KindItem:
		m.Toggle(p.Key)
	case scene.KindPlan:
		if e, ok := m.PlanEntryByKey(p.Key); ok && e.Cookable() {
			a.nav++
			m.OpenRecipe(e.Recipe.Slug, e.StartScale())
		}
	case scene.KindFinish:
		a.nav++
		m.Finish()
	case scene.KindSheet:
		m.ToggleSheet()
	case scene.KindTimer:
		if t, ok := m.StepTimer(p.N); ok {
			_ = a.startTimer(t)
		}
	}
	if c == nil {
		return
	}
	switch p.Kind {
	case scene.KindNext:
		if c.Last() {
			a.nav++
			m.Finish()
		} else {
			c.Next()
		}
	case scene.KindBack:
		c.Back()
	case scene.KindDot:
		// A chip page dot (a device without the dots block): debounced with Back and Next above, as the
		// chip it is lights nothing on the screen before the add-on patches it.
		c.Go(p.N)
	}
}

// servings is the servings stepper moved: a step up or down from what the page showed, which the model
// takes to whole servings (or halves) as the native page does, and the stepper is patched to that. Each
// is counted, never debounced: three quick taps on + are three servings more. A − at the least or a +
// at the most is drawn faint by the device and sends nothing.
func (a *App) servings(ev api.ChangeEvent) {
	v, ok := ev.Number()
	c := a.m.Open()
	if !ok || c == nil {
		return
	}
	a.m.Touched()
	old, _, _, _ := c.Bounds()
	switch {
	case v > old:
		c.More()
	case v < old:
		c.Less()
	}
	// The device shows v already: put it in the last scene sent, so the patch to the model's value goes
	// whenever the two differ. The ingredients it rescales go as a patch of their column (ingredients),
	// so the page's lists keep their scrolls.
	if a.page != nil {
		if b, ok := a.page.Find(scene.IDServings); ok && b.Value != nil {
			nv := v
			b.Value = &nv
		}
	}
}

// reconcileTimers marks done the pills whose timers the daemon no longer has (it restarted, or they were
// canceled while the add-on was away): a countdown naming a timer that is not the add-on's is refused.
func (a *App) reconcileTimers() {
	ctx, cancel := a.ctx(2 * time.Second)
	defer cancel()
	ts, err := a.host.Timers(ctx)
	if err != nil {
		// Not known: the pills stay as they are rather than every running one shown done.
		a.opt.Log.Warn("mealie: the device's timers could not be read", "err", err)
		return
	}
	alive := map[string]bool{}
	for _, t := range ts {
		if t.Running {
			alive[t.ID] = true
		}
	}
	a.m.KeepTimers(alive)
}

// errNoTimerID is a timer.start answered with no id.
var errNoTimerID = errors.New("no timer id")

// startTimer starts a step's timer on the device; the error is the daemon's refusal.
func (a *App) startTimer(t model.TimerStart) error {
	ctx, cancel := a.ctx(2 * time.Second)
	defer cancel()
	id, err := a.host.StartTimer(ctx, text.Clean(t.Name, false), t.D)
	if err == nil && id == "" {
		err = errNoTimerID
	}
	if err != nil {
		a.opt.Log.Warn("mealie: a step's timer could not be started", "err", err)
		return err
	}
	a.m.TimerStarted(t, id)
	return nil
}

// swipe is a swipe across the page: the plan's strip moves a card; a step page turns (left never
// finishes, right goes back).
func (a *App) swipe(dir string) {
	by := 1
	if dir == api.SwipeRight {
		by = -1
	}
	a.m.Touched()
	switch a.m.View() {
	case model.Plan:
		a.m.SlidePlan(by)
	case model.Cooking:
		if c := a.m.Open(); c != nil && !a.m.Debounce(model.Nav) {
			if by > 0 && !c.Last() {
				c.Next()
			} else if by < 0 {
				c.Back()
			}
		}
	}
}

// back is the back gesture: a step back while cooking, from the overview to the plan, else the page
// put away.
func (a *App) back() {
	if a.m.View() == model.Cooking {
		a.m.Touched()
		if c := a.m.Open(); c != nil && c.Step() > 0 {
			c.Back()
			return
		}
		a.nav++
		a.m.SetView(model.Plan)
		return
	}
	ctx, cancel := a.ctx(2 * time.Second)
	defer cancel()
	_ = a.host.CloseScreen(ctx)
}

// syncAwake holds the screen awake while cooking, renews the hold every 25 min, and lets it go.
func (a *App) syncAwake() {
	want := a.m.WantAwake()
	now := a.now()
	ctx, cancel := a.ctx(2 * time.Second)
	defer cancel()
	switch {
	case want && a.awake == "":
		h, err := a.host.HoldAwake(ctx, model.AwakeHold)
		if err == nil {
			a.awake, a.awakeAt = h.Handle, now
		}
	case want && now.Sub(a.awakeAt) >= model.AwakeRenew:
		if _, err := a.host.RenewAwake(ctx, a.awake, model.AwakeHold); err != nil {
			a.awake = ""
		} else {
			a.awakeAt = now
		}
	case !want && a.awake != "":
		_ = a.host.ReleaseAwake(ctx, a.awake)
		a.awake = ""
	}
}

// AwakeHandle is the hold in force, "" for none (for tests).
func (a *App) AwakeHandle() string { return a.awake }

// syncEntities sets the entities whose state changed: the keep-awake switch and the list shown.
func (a *App) syncEntities() {
	a.setEntity("keep_awake", a.m.Config().KeepAwake)
	if name := a.m.ListName(text.T(a.lang, "meals_shopping_list")); name != "" {
		a.setEntity("shopping_list", truncate(text.Clean(name, false), api.MaxEntityText))
	}
}

func (a *App) setEntity(id string, state any) {
	if old, ok := a.entities[id]; ok && old == state {
		return
	}
	ctx, cancel := a.ctx(2 * time.Second)
	defer cancel()
	if err := a.host.SetEntity(ctx, id, state); err != nil {
		a.opt.Log.Warn("mealie: an entity's state was refused", "id", id, "err", err)
		return
	}
	a.entities[id] = state
}

// entityCommand is Home Assistant turning the keep-awake switch.
func (a *App) entityCommand(c api.EntityCommand) {
	if c.ID != "keep_awake" {
		return
	}
	on, ok := c.State.(bool)
	if !ok {
		return
	}
	a.prefs.KeepAwake = &on
	a.prefs.save(a.opt.StateDir, a.opt.Log)
	cfg := a.m.Config()
	cfg.KeepAwake = on
	a.m.SetConfig(cfg)
	delete(a.entities, "keep_awake")
}

// prefs is what the add-on keeps in its state folder: the keep-awake switch as Home Assistant last set it.
type prefs struct {
	KeepAwake *bool `json:"keep_awake,omitempty"`
}

func loadPrefs(dir string) prefs {
	var p prefs
	if dir == "" {
		return p
	}
	b, err := os.ReadFile(filepath.Join(dir, "prefs.json"))
	if err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p
}

func (p prefs) save(dir string, log *slog.Logger) {
	if dir == "" {
		return
	}
	b, _ := json.Marshal(p)
	tmp := filepath.Join(dir, "prefs.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		log.Warn("mealie: prefs not saved", "err", err)
		return
	}
	_ = os.Rename(tmp, filepath.Join(dir, "prefs.json"))
}

// applySettings reads the settings: the address (ParseURL's rules), the token, the list, keep-awake, the
// card and its hours (card_from, card_until: whole hours 0 to 24, anything else is the default). first is
// hello's, where the switch Home Assistant last set wins over the setting; after it a setting that changed
// wins and is kept.
func (a *App) applySettings(v map[string]any, first bool) {
	str := func(k string) string { s, _ := v[k].(string); return strings.TrimSpace(s) }
	flag := func(k string, def bool) bool {
		if b, ok := v[k].(bool); ok {
			return b
		}
		return def
	}
	// An hour of the day, 0 to 24; a number set on the setup page comes as a float64.
	hour := func(k string, def int) int {
		var h float64
		switch x := v[k].(type) {
		case float64:
			h = x
		case int:
			h = float64(x)
		default:
			return def
		}
		if h < 0 || h > 24 || h != math.Trunc(h) {
			return def
		}
		return int(h)
	}
	// A Spot or a Dot has no card to draw (nor a page): nothing is fetched for one.
	cfg := model.Config{Token: str("token"), List: str("list"), Card: flag("card", true) && a.screen,
		CardFrom: hour("card_from", model.DefaultCardFrom), CardUntil: hour("card_until", model.DefaultCardUntil)}
	if addr := str("address"); addr != "" {
		u, err := mealie.ParseURL(addr)
		if err != nil {
			cfg.BadAddress = true
		}
		cfg.URL = u
	}
	setting := flag("keep_awake", true)
	switch {
	case a.prefs.KeepAwake != nil && (first || a.settingKeep == nil || *a.settingKeep == setting):
		cfg.KeepAwake = *a.prefs.KeepAwake
	default:
		cfg.KeepAwake = setting
		if a.prefs.KeepAwake != nil {
			a.prefs.KeepAwake = &setting
			a.prefs.save(a.opt.StateDir, a.opt.Log)
		}
	}
	a.settingKeep = &setting
	a.applyZone(str("time_zone"))
	a.m.Hour12 = text.Hour12(str("clock"), a.tag)
	a.settingsLoaded = true
	if a.m.SetConfig(cfg) {
		a.opt.Log.Info("mealie: settings changed", "set", cfg.Set())
	}
}

// applyZone sets the zone "today" and the clock times are read in: the time_zone setting (an IANA
// name such as Europe/Berlin) when it reads, else the zone the add-on started with. A device's zone
// file can be root's alone (on some builds /etc/localtime points into a 0700 folder), so there Go falls back
// to UTC and the setting is the way to get local time.
func (a *App) applyZone(name string) {
	loc := a.devLoc
	if name != "" {
		l, err := time.LoadLocation(name)
		if err != nil {
			a.opt.Log.Warn("mealie: time zone not known, keeping the device's", "time_zone", name, "zone", loc.String())
		} else {
			loc = l
		}
	}
	if loc.String() == a.opt.Loc.String() {
		return
	}
	a.opt.Loc = loc
	a.m.SetLoc(loc)
	a.opt.Log.Info("mealie: time zone", "zone", loc.String())
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// errorsIs is errors.Is, for the command file.
var errorsIs = errors.Is
