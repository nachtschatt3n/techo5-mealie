// Package hosttest is a stand-in for the daemon: an app.Host that records every request in order,
// checks scenes and patches as the device does, keeps the page and the card as patched, and answers
// timers and holds with made-up handles. The app's tests and scenedump use it.
package hosttest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Call is one request the add-on made.
type Call struct {
	Op    string
	On    string
	ID    string
	Name  string
	Text  string
	OK    bool
	Call  uint64
	State any
	D     time.Duration
	Block api.Block
	Bytes int
	At    time.Time
}

func (c Call) String() string {
	switch c.Op {
	case api.OpCommandReply, api.OpSettingsReply:
		return fmt.Sprintf("%s call=%d ok=%v %s", c.Op, c.Call, c.OK, c.Text)
	case api.OpScenePatch:
		return fmt.Sprintf("%s %s %s", c.Op, c.On, c.ID)
	case api.OpSceneSet:
		return fmt.Sprintf("%s %s", c.Op, c.On)
	case api.OpTimerStart:
		return fmt.Sprintf("%s %q %s", c.Op, c.Name, c.D)
	case api.OpEntitySet:
		return fmt.Sprintf("%s %s=%v", c.Op, c.ID, c.State)
	case api.OpImagePut, api.OpImageDrop:
		return fmt.Sprintf("%s %s %d", c.Op, c.Name, c.Bytes)
	}
	return c.Op
}

// Recorder is the stand-in daemon.
type Recorder struct {
	mu     sync.Mutex
	calls  []Call
	page   *api.Block
	card   *api.Block
	form   string // the card's (api.CardForms), "" for none
	images map[string][]byte
	timers int
	alive  map[string]string // running timers, by id: their names
	holds  int
	// Refuse makes the op named answer this error.
	Refuse map[string]error
	// NoColors makes it a daemon before v1.6.58, which reads a scene strictly and has no section color:
	// a scene.set or scene.patch naming one is refused as that daemon refuses it.
	NoColors bool
	// NoListSpacing makes it a daemon before v1.6.60, which has no list spacing: a scene.set or
	// scene.patch with a list that has one is refused as that daemon's ValidScene refuses it.
	NoListSpacing bool
	// NoBarChips makes it a daemon before the name bar's chips (addon-bar-chips): a scene.set or
	// scene.patch with a "bar" is refused as its strict reading refuses an unknown key.
	NoBarChips bool
	// NoDots makes it a daemon before the dots block (addon-dots): a scene.set or scene.patch with one is
	// refused as its strict reading refuses the block's unknown "count".
	NoDots bool
	// NoSmallStepper makes it a daemon without the small stepper (upstream PR addon-compact-stepper): a
	// scene.set or scene.patch with a stepper that has a size is refused, as such a daemon refuses it.
	NoSmallStepper bool
	// NoCardLine makes it a daemon without the line card (upstream PR addon-card-line): a scene.set with
	// a form is refused, as such a daemon refuses any key it does not know.
	NoCardLine bool
	// Now stamps the calls.
	Now func() time.Time
}

// New is a recorder.
func New() *Recorder {
	return &Recorder{images: map[string][]byte{}, alive: map[string]string{}, Refuse: map[string]error{}, Now: time.Now}
}

func (r *Recorder) add(c Call) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c.At = r.Now()
	r.calls = append(r.calls, c)
	return r.Refuse[c.Op]
}

// Calls is every request so far.
func (r *Recorder) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Call(nil), r.calls...)
}

// Ops is the requests of op so far.
func (r *Recorder) Ops(op string) []Call {
	var out []Call
	for _, c := range r.Calls() {
		if c.Op == op {
			out = append(out, c)
		}
	}
	return out
}

// Reset forgets the calls so far (the scenes and images are kept).
func (r *Recorder) Reset() {
	r.mu.Lock()
	r.calls = nil
	r.mu.Unlock()
}

// Page is the page as set and patched, and whether one has been set.
func (r *Recorder) Page() (api.Block, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.page == nil {
		return api.Block{}, false
	}
	return r.page.Clone(), true
}

// Card is the card as set, and whether one is up.
func (r *Recorder) Card() (api.Block, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.card == nil {
		return api.Block{}, false
	}
	return r.card.Clone(), true
}

// Changed is a tap on a stepper on the page as the device takes it: it shows the new number at once,
// before the add-on hears of it (the change event), and keeps showing it unless the add-on patches the
// block otherwise.
func (r *Recorder) Changed(id string, v float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.page == nil {
		return
	}
	if b, ok := r.page.Find(id); ok && b.Type == api.BlockStepper {
		b.Value = &v
	}
}

// Images is the images put, by name.
func (r *Recorder) Images() map[string][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string][]byte{}
	for k, v := range r.images {
		out[k] = v
	}
	return out
}

// Replies is the command replies so far, in order.
func (r *Recorder) Replies() []Call { return r.Ops(api.OpCommandReply) }

// errColor is a v1.6.55 daemon's answer to a section color (serve.args, addonapi.Unmarshal).
func errColor(op string) error {
	return api.Errorf(api.CodeBadRequest, `%s's arguments do not read: json: unknown field "color"`, op)
}

// listSpacing is whether b holds a list with a spacing.
func listSpacing(b api.Block) bool {
	if b.Type == api.BlockList && b.Spacing != "" {
		return true
	}
	for _, c := range b.Children {
		if listSpacing(c) {
			return true
		}
	}
	for _, s := range b.Sections {
		for _, it := range s.Items {
			if listSpacing(it) {
				return true
			}
		}
	}
	return false
}

// errSpacing is a v1.6.58 daemon's answer to a list's spacing (addonapi.ValidScene).
var errSpacing = api.Errorf(api.CodeBadRequest, "a list has no spacing")

// stepperSize is a stepper in b that has a size, and whether there is one.
func stepperSize(b api.Block) (api.Block, bool) {
	if b.Type == api.BlockStepper && b.Size != "" {
		return b, true
	}
	for _, c := range b.Children {
		if s, ok := stepperSize(c); ok {
			return s, true
		}
	}
	for _, s := range b.Sections {
		for _, it := range s.Items {
			if st, ok := stepperSize(it); ok {
				return st, true
			}
		}
	}
	return api.Block{}, false
}

// errStepperSize is a daemon's answer, before the small stepper, to a stepper with a size
// (addonapi.ValidScene: a field its type does not have).
func errStepperSize(st api.Block) error {
	return api.Errorf(api.CodeBadRequest, "the stepper %s has no size", st.ID)
}

// namesColor is whether b, as sent, names a section color.
func namesColor(b api.Block) bool {
	raw, _ := api.Marshal(b)
	return strings.Contains(string(raw), `"color":`)
}

// errBar is an older daemon's answer to a page's bar chips (serve.args, addonapi.Unmarshal).
func errBar(op string) error {
	return api.Errorf(api.CodeBadRequest, `%s's arguments do not read: json: unknown field "bar"`, op)
}

// hasDots is whether b holds a dots block.
func hasDots(b api.Block) bool {
	if b.Type == api.BlockDots {
		return true
	}
	for _, c := range b.Children {
		if hasDots(c) {
			return true
		}
	}
	for _, s := range b.Sections {
		for _, it := range s.Items {
			if hasDots(it) {
				return true
			}
		}
	}
	return false
}

// errCount is an older daemon's answer to a dots block (serve.args, addonapi.Unmarshal).
func errCount(op string) error {
	return api.Errorf(api.CodeBadRequest, `%s's arguments do not read: json: unknown field "count"`, op)
}

func (r *Recorder) SetScene(_ context.Context, on string, root api.Block) error {
	if r.NoBarChips && len(root.Bar) > 0 {
		_ = r.add(Call{Op: api.OpSceneSet, On: on, Text: "refused: bar"})
		return errBar(api.OpSceneSet)
	}
	if r.NoDots && hasDots(root) {
		_ = r.add(Call{Op: api.OpSceneSet, On: on, Text: "refused: dots"})
		return errCount(api.OpSceneSet)
	}
	if r.NoColors && namesColor(root) {
		_ = r.add(Call{Op: api.OpSceneSet, On: on, Text: "refused: color"})
		return errColor(api.OpSceneSet)
	}
	if r.NoListSpacing && listSpacing(root) {
		_ = r.add(Call{Op: api.OpSceneSet, On: on, Text: "refused: spacing"})
		return errSpacing
	}
	if st, ok := stepperSize(root); ok && r.NoSmallStepper {
		_ = r.add(Call{Op: api.OpSceneSet, On: on, Text: "refused: stepper size"})
		return errStepperSize(st)
	}
	if err := api.ValidScene(on, root, nil); err != nil {
		_ = r.add(Call{Op: api.OpSceneSet, On: on, Text: "refused: " + err.Error()})
		return err
	}
	if err := r.add(Call{Op: api.OpSceneSet, On: on, Block: root.Clone()}); err != nil {
		return err
	}
	r.mu.Lock()
	b := root.Clone()
	if on == api.OnCard {
		r.card, r.form = &b, ""
	} else {
		r.page = &b
	}
	r.mu.Unlock()
	return nil
}

// SetCardForm is scene.set of the card in a form, checked in it as the daemon checks it; with NoCardLine
// it is refused as such a daemon's strict reading refuses it.
func (r *Recorder) SetCardForm(_ context.Context, form string, root api.Block) error {
	if r.NoCardLine && form != "" {
		_ = r.add(Call{Op: api.OpSceneSet, On: api.OnCard, Text: "refused: form"})
		return api.Errorf(api.CodeBadRequest, `%s's arguments do not read: json: unknown field "form"`, api.OpSceneSet)
	}
	if err := api.ValidSceneForm(api.OnCard, form, root, nil); err != nil {
		_ = r.add(Call{Op: api.OpSceneSet, On: api.OnCard, Text: "refused: " + err.Error()})
		return err
	}
	if err := r.add(Call{Op: api.OpSceneSet, On: api.OnCard, Block: root.Clone()}); err != nil {
		return err
	}
	r.mu.Lock()
	b := root.Clone()
	r.card, r.form = &b, form
	r.mu.Unlock()
	return nil
}

// CardForm is the form the card was last set in (api.FormLine, "" for none).
func (r *Recorder) CardForm() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.form
}

func (r *Recorder) PatchScene(_ context.Context, on, id string, with api.Block) error {
	if r.NoDots && hasDots(with) {
		_ = r.add(Call{Op: api.OpScenePatch, On: on, ID: id, Text: "refused: dots"})
		return errCount(api.OpScenePatch)
	}
	if r.NoColors && namesColor(with) {
		_ = r.add(Call{Op: api.OpScenePatch, On: on, ID: id, Text: "refused: color"})
		return errColor(api.OpScenePatch)
	}
	if r.NoListSpacing && listSpacing(with) {
		_ = r.add(Call{Op: api.OpScenePatch, On: on, ID: id, Text: "refused: spacing"})
		return errSpacing
	}
	if st, ok := stepperSize(with); ok && r.NoSmallStepper {
		_ = r.add(Call{Op: api.OpScenePatch, On: on, ID: id, Text: "refused: stepper size"})
		return errStepperSize(st)
	}
	r.mu.Lock()
	cur, form := r.page, ""
	if on == api.OnCard {
		cur, form = r.card, r.form
	}
	r.mu.Unlock()
	if cur == nil {
		return api.Errorf(api.CodeBadRequest, "no scene to patch")
	}
	out, ok, err := cur.Patched(id, with)
	switch {
	case err != nil:
		return err
	case !ok:
		_ = r.add(Call{Op: api.OpScenePatch, On: on, ID: id, Text: "refused: no such id"})
		return api.Errorf(api.CodeBadRequest, "no block %s", id)
	}
	if err := api.ValidSceneForm(on, form, out, nil); err != nil {
		_ = r.add(Call{Op: api.OpScenePatch, On: on, ID: id, Text: "refused: " + err.Error()})
		return err
	}
	if err := r.add(Call{Op: api.OpScenePatch, On: on, ID: id, Block: with.Clone()}); err != nil {
		return err
	}
	r.mu.Lock()
	if on == api.OnCard {
		r.card = &out
	} else {
		r.page = &out
	}
	r.mu.Unlock()
	return nil
}

func (r *Recorder) ClearCard(context.Context) error {
	r.mu.Lock()
	r.card, r.form = nil, ""
	r.mu.Unlock()
	return r.add(Call{Op: api.OpCardClear})
}

func (r *Recorder) OpenScreen(context.Context) error {
	r.mu.Lock()
	none := r.page == nil
	r.mu.Unlock()
	if none {
		_ = r.add(Call{Op: api.OpScreenOpen, Text: "refused: no page"})
		return api.Errorf(api.CodeBadRequest, "no page set")
	}
	return r.add(Call{Op: api.OpScreenOpen})
}

func (r *Recorder) CloseScreen(context.Context) error { return r.add(Call{Op: api.OpScreenClose}) }

func (r *Recorder) StartTimer(_ context.Context, name string, d time.Duration) (string, error) {
	if err := r.add(Call{Op: api.OpTimerStart, Name: name, D: d}); err != nil {
		return "", err
	}
	r.mu.Lock()
	r.timers++
	id := fmt.Sprintf("local:%d", r.timers)
	r.alive[id] = name
	r.mu.Unlock()
	return id, nil
}

// Timers lists the timers started and not ended (EndTimer).
func (r *Recorder) Timers(context.Context) ([]api.Timer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []api.Timer
	for id, name := range r.alive {
		out = append(out, api.Timer{ID: id, Name: name, Running: true})
	}
	return out, nil
}

// EndTimer forgets a timer, as a daemon restart or a cancel on the device does.
func (r *Recorder) EndTimer(id string) {
	r.mu.Lock()
	delete(r.alive, id)
	r.mu.Unlock()
}

func (r *Recorder) HoldAwake(_ context.Context, d time.Duration) (api.Awake, error) {
	if err := r.add(Call{Op: api.OpAwakeHold, D: d}); err != nil {
		return api.Awake{}, err
	}
	r.mu.Lock()
	r.holds++
	h := fmt.Sprintf("h%d", r.holds)
	r.mu.Unlock()
	return api.Awake{Handle: h, Until: r.Now().Add(d)}, nil
}

func (r *Recorder) RenewAwake(_ context.Context, h string, d time.Duration) (api.Awake, error) {
	return api.Awake{Handle: h, Until: r.Now().Add(d)}, r.add(Call{Op: api.OpAwakeRenew, ID: h, D: d})
}

func (r *Recorder) ReleaseAwake(_ context.Context, h string) error {
	return r.add(Call{Op: api.OpAwakeRelease, ID: h})
}

func (r *Recorder) ReplyCommand(_ context.Context, call uint64, ok bool, text string) error {
	if len([]rune(text)) > api.MaxAnswer {
		return api.Errorf(api.CodeTooLarge, "answer too long")
	}
	return r.add(Call{Op: api.OpCommandReply, Call: call, OK: ok, Text: text})
}

func (r *Recorder) ReplyTest(_ context.Context, call uint64, ok bool, text string) error {
	if len([]rune(text)) > api.MaxTestAnswer {
		return api.Errorf(api.CodeTooLarge, "answer too long")
	}
	return r.add(Call{Op: api.OpSettingsReply, Call: call, OK: ok, Text: text})
}

func (r *Recorder) SetEntity(_ context.Context, id string, state any) error {
	return r.add(Call{Op: api.OpEntitySet, ID: id, State: state})
}

func (r *Recorder) PutImage(_ context.Context, name string, b []byte) (api.ImageBudget, error) {
	if !api.ValidName(name) {
		return api.ImageBudget{}, api.Errorf(api.CodeBadRequest, "bad name %q", name)
	}
	if err := api.ImageBytes(b); err != nil {
		_ = r.add(Call{Op: api.OpImagePut, Name: name, Bytes: len(b), Text: "refused: " + err.Error()})
		return api.ImageBudget{}, err
	}
	if err := r.add(Call{Op: api.OpImagePut, Name: name, Bytes: len(b)}); err != nil {
		return api.ImageBudget{}, err
	}
	r.mu.Lock()
	r.images[name] = append([]byte(nil), b...)
	r.mu.Unlock()
	return api.ImageBudget{Budget: api.MaxImageBudget}, nil
}

func (r *Recorder) DropImage(_ context.Context, name string) (api.ImageBudget, error) {
	r.mu.Lock()
	delete(r.images, name)
	r.mu.Unlock()
	return api.ImageBudget{Budget: api.MaxImageBudget}, r.add(Call{Op: api.OpImageDrop, Name: name})
}

// Texts is every text block's, label's, unit's and heading's words in a scene, in order, for tests that
// look for words.
func Texts(b api.Block) []string {
	var out []string
	var walk func(*api.Block)
	walk = func(x *api.Block) {
		for _, s := range []string{x.Text, x.Label, x.Unit} {
			if s != "" {
				out = append(out, s)
			}
		}
		for i := range x.Children {
			walk(&x.Children[i])
		}
		for s := range x.Sections {
			if h := x.Sections[s].Heading; h != "" {
				out = append(out, h)
			}
			for i := range x.Sections[s].Items {
				walk(&x.Sections[s].Items[i])
			}
		}
	}
	walk(&b)
	return out
}

// Has is whether words appear in the scene.
func Has(b api.Block, words string) bool {
	for _, t := range Texts(b) {
		if strings.Contains(t, words) {
			return true
		}
	}
	return false
}
