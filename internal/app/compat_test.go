package app

import (
	"strings"
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/hosttest"
	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
)

// colors is whether the page as the stand-in daemon has it names a section color.
func colors(t *testing.T, r *rig) bool {
	t.Helper()
	raw, err := api.Marshal(r.page())
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(raw), `"color":`)
}

// walk drives the add-on through every view: the shopping list, the plan, a recipe's overview and a step.
func walk(t *testing.T, r *rig, each func(view string)) {
	t.Helper()
	r.shown(true)
	each("shopping")
	r.touch("view_plan")
	each("plan")
	wantOK(t, r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`), ShowAnswer{Page: "cooking", Title: "Tomato soup"})
	each("cook-0")
	r.touch("next")
	r.touch("next")
	each("cook-2")
}

// A v1.6.58 device is sent its section colors; a v1.6.55 one never is, so nothing it would refuse is
// sent.
func TestSectionColorsByVersion(t *testing.T) {
	r := newRig(t, rigOpt{version: "v1.6.58"})
	any := false
	walk(t, r, func(string) { any = any || colors(t, r) })
	if !any {
		t.Error("a v1.6.58 device was sent no section color in any view")
	}
	for _, v := range []string{"v1.6.55"} {
		r := newRig(t, rigOpt{version: v, noColors: true})
		walk(t, r, func(view string) {
			if colors(t, r) {
				t.Errorf("%q %s: a section color was sent", v, view)
			}
		})
		for _, c := range r.rec.Calls() {
			if strings.HasPrefix(c.Text, "refused") {
				t.Errorf("%q: %s %s %s", v, c.Op, c.ID, c.Text)
			}
		}
	}
}

// A daemon that says a newer release than it reads (a development build stamped v1.6.58 on older code) refuses
// the first scene with a color: the add-on sends it again without, and sends none from then on.
func TestSectionColorRefusedFallsBack(t *testing.T) {
	r := newRig(t, rigOpt{version: "v1.6.58", noColors: true})
	walk(t, r, func(view string) {
		if colors(t, r) {
			t.Errorf("%s: a section color is on the page", view)
		}
	})
	var refused, after int
	for _, c := range r.rec.Calls() {
		switch {
		case c.Text == "refused: color":
			refused++
		case refused > 0 && (c.Op == api.OpSceneSet || c.Op == api.OpScenePatch):
			after++
		}
	}
	if refused != 1 {
		t.Errorf("%d scenes refused for a color, want exactly the first", refused)
	}
	if after == 0 {
		t.Error("nothing was sent after the refusal")
	}
	if r.a.feat.SectionColors {
		t.Error("the add-on still sends colors")
	}
	// A new connection asks again by the welcome.
	r.a.Connect(hosttest.New(), api.Welcome{API: 1, Addon: "techo5-mealie", Device: api.Device{Family: "show", Width: 1280, Height: 800, Language: "en", Version: "v1.6.58"}})
	if !r.a.feat.SectionColors {
		t.Error("a new v1.6.58 connection does not send colors")
	}
}

// A v1.6.64 device (centered wide labels, #862, and none of the other #720 changes) is sent nothing it
// would refuse: a stand-in daemon that refuses the name bar's chips, the dots block and the small
// stepper is never refused, on any view, and the add-on keeps the v1.6.64 level.
func TestRelease1664IsNeverRefused(t *testing.T) {
	r := newRig(t, rigOpt{version: "v1.6.64"})
	r.rec.NoBarChips = true
	r.rec.NoDots = true
	r.rec.NoSmallStepper = true
	walk(t, r, func(view string) {
		if r.page().Type == "" {
			t.Errorf("%s: no page drawn", view)
		}
	})
	for _, c := range r.rec.Calls() {
		if strings.HasPrefix(c.Text, "refused") {
			t.Errorf("%s %s %s", c.Op, c.ID, c.Text)
		}
	}
	if r.a.feat != scene.V1664 {
		t.Errorf("features %+v, want %+v", r.a.feat, scene.V1664)
	}
}

// A v1.6.65 device (the name bar's chips, the dots block and the small stepper, #861, #863 and #864)
// is sent nothing it would refuse, on any view, and the add-on keeps the level it chose (scene.Next).
func TestRelease1665IsNeverRefused(t *testing.T) {
	r := newRig(t, rigOpt{version: "v1.6.65"})
	walk(t, r, func(view string) {
		if r.page().Type == "" {
			t.Errorf("%s: no page drawn", view)
		}
	})
	for _, c := range r.rec.Calls() {
		if strings.HasPrefix(c.Text, "refused") {
			t.Errorf("%s %s %s", c.Op, c.ID, c.Text)
		}
	}
	if r.a.feat != scene.Next {
		t.Errorf("features %+v, want %+v", r.a.feat, scene.Next)
	}
}

// spaced is whether the page as the stand-in daemon has it holds a list with a spacing or a checkbox icon.
func spaced(t *testing.T, r *rig) (spacing, icons bool) {
	t.Helper()
	raw, err := api.Marshal(r.page())
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	return strings.Contains(s, `"type":"list","spacing"`) || strings.Contains(s, `"spacing":"small","sections"`),
		strings.Contains(s, scene.IconBoxOpen) || strings.Contains(s, scene.IconBoxChecked)
}

// A v1.6.60 device is sent lists at small spacing with checkbox icons; a v1.6.58 one gets neither (the
// checkboxes as box characters), and nothing either sends is refused.
func TestListSpacingByVersion(t *testing.T) {
	for v, want := range map[string]bool{"v1.6.60": true, "v1.6.58": false, "v1.6.55": false} {
		r := newRig(t, rigOpt{version: v, noColors: v == "v1.6.55"})
		anySpacing, anyIcons := false, false
		walk(t, r, func(view string) {
			s, i := spaced(t, r)
			anySpacing, anyIcons = anySpacing || s, anyIcons || i
		})
		if anySpacing != want || anyIcons != want {
			t.Errorf("%s: spacing %v, checkbox icons %v, want %v", v, anySpacing, anyIcons, want)
		}
		for _, c := range r.rec.Calls() {
			if strings.HasPrefix(c.Text, "refused") {
				t.Errorf("%s: %s %s %s", v, c.Op, c.ID, c.Text)
			}
		}
	}
}

// A build with no release stamped in (a development build says v0.0.0-dev) is sent everything and narrowed by
// what it refuses: on code with every #720 change it keeps them all; on v1.6.60 code it keeps the spacing
// and the checkbox icons; on v1.6.58 code it is refused once for spacing and keeps the colors; on v1.6.55 code it is refused for a color, then for
// spacing, and ends with neither. Every view is drawn in the end.
func TestUnstampedBuildNarrowsByRefusal(t *testing.T) {
	for _, tc := range []struct {
		name                                          string
		noColors, noSpacing, noBar, noDots, noStepper bool
		want                                          scene.Features
	}{
		{"every #720 change", false, false, false, false, false, scene.Full},
		{"v1.6.60 code", false, false, true, true, true, scene.V1660},
		{"v1.6.58 code", false, true, true, true, true, scene.V1658},
		{"v1.6.55 code", true, true, true, true, true, scene.Legacy},
	} {
		for _, v := range []string{"v0.0.0-dev", ""} {
			r := newRig(t, rigOpt{version: v, noColors: tc.noColors})
			r.rec.NoListSpacing = tc.noSpacing
			r.rec.NoBarChips = tc.noBar
			r.rec.NoDots = tc.noDots
			r.rec.NoSmallStepper = tc.noStepper
			walk(t, r, func(view string) {
				if r.page().Type == "" {
					t.Errorf("%s %q %s: no page drawn", tc.name, v, view)
				}
				// Only the shopping list has checkboxes; every view has a list.
				s, i := spaced(t, r)
				if s != tc.want.ListSpacing || (view == "shopping" && i != tc.want.ListSpacing) || (i && !tc.want.ListSpacing) {
					t.Errorf("%s %q %s: spacing %v, checkbox icons %v, want %v", tc.name, v, view, s, i, tc.want.ListSpacing)
				}
				if c := colors(t, r); c && !tc.want.SectionColors {
					t.Errorf("%s %q %s: a section color is on the page", tc.name, v, view)
				}
			})
			if r.a.feat != tc.want {
				t.Errorf("%s %q: features %+v, want %+v", tc.name, v, r.a.feat, tc.want)
			}
		}
	}
}

// A daemon that says v1.6.60 but has no list spacing refuses the first scene with one: the add-on sends
// it again without (and with box characters), and sends none from then on.
func TestListSpacingRefusedFallsBack(t *testing.T) {
	r := newRig(t, rigOpt{version: "v1.6.60"})
	r.rec.NoListSpacing = true
	walk(t, r, func(view string) {
		if s, i := spaced(t, r); s || i {
			t.Errorf("%s: spacing %v, checkbox icons %v on the page", view, s, i)
		}
	})
	refused := 0
	for _, c := range r.rec.Calls() {
		if c.Text == "refused: spacing" {
			refused++
		}
	}
	if refused == 0 {
		t.Error("nothing was refused for spacing: the check does not bite")
	}
	if r.a.feat.ListSpacing || !r.a.feat.SectionColors {
		t.Errorf("features after the refusal %+v", r.a.feat)
	}
}

// A build that takes everything but the small stepper (a development build on v1.6.60 code, say) refuses the
// first scene with it: the add-on sends it again with the stepper at its default size, from then on,
// and the servings still work.
func TestSmallStepperRefusedFallsBack(t *testing.T) {
	r := newRig(t, rigOpt{version: "v0.0.0-dev"})
	r.rec.NoSmallStepper = true
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	st, ok := r.block(scene.IDServings)
	if !ok || st.Type != api.BlockStepper || st.Size != "" {
		t.Fatalf("servings %+v, want a stepper at the default size", st)
	}
	refused := 0
	for _, c := range r.rec.Calls() {
		if c.Text == "refused: stepper size" {
			refused++
		}
	}
	if refused != 1 {
		t.Errorf("refused %d times for the stepper's size, want once", refused)
	}
	want := scene.Full
	want.SmallStepper = false
	if r.a.feat != want {
		t.Errorf("features after the refusal %+v", r.a.feat)
	}
	r.step(1)
	if st, _ := r.block(scene.IDServings); st.Value == nil || *st.Value != 5 {
		t.Errorf("+ after the fallback gave %+v", st)
	}
}

// A release (none has the small stepper yet) is sent the servings stepper at its default size, never
// refused.
func TestSmallStepperByVersion(t *testing.T) {
	r := newRig(t, rigOpt{version: "v1.6.61"})
	r.rec.NoSmallStepper = true
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	if st, ok := r.block(scene.IDServings); !ok || st.Size != "" {
		t.Errorf("servings %+v on v1.6.61", st)
	}
	for _, c := range r.rec.Calls() {
		if strings.HasPrefix(c.Text, "refused") {
			t.Errorf("%s %s %s", c.Op, c.ID, c.Text)
		}
	}
}

// A build that takes everything but the dots block refuses the first step page with it: the add-on
// sends it again with chip dots, from then on, and a tap on one goes to its page.
func TestDotsRefusedFallsBack(t *testing.T) {
	r := newRig(t, rigOpt{version: "v0.0.0-dev"})
	r.rec.NoDots = true
	r.shown(true)
	r.cmd("show", `{"page":"recipe","recipe":"tomato-soup"}`)
	r.touch(scene.IDNext)
	if _, ok := r.block(scene.IDDots); ok {
		t.Fatal("the dots block is on the page")
	}
	if _, ok := r.block("dot_1"); !ok {
		t.Fatalf("no chip dot for step 1: %+v", r.page())
	}
	refused := 0
	for _, c := range r.rec.Calls() {
		if c.Text == "refused: dots" {
			refused++
		}
	}
	if refused != 1 {
		t.Errorf("refused %d times for the dots, want once", refused)
	}
	want := scene.Full
	want.Dots = false
	if r.a.feat != want {
		t.Errorf("features after the refusal %+v", r.a.feat)
	}
	r.touch("dot_3")
	if got := r.a.Model().Open().Step(); got != 3 {
		t.Errorf("a tap on dot 3: on step %d", got)
	}
	if d, ok := r.block("dot_3"); !ok || !d.Selected {
		t.Errorf("dot 3 after the tap %+v", d)
	}
}
