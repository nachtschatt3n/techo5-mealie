package scene_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
)

func TestFeaturesFor(t *testing.T) {
	for v, want := range map[string]scene.Features{
		// v1.6.64 has centered wide labels (#862); no release has the other #720 changes yet.
		"v1.6.64": scene.V1664, "1.6.64": scene.V1664, "v1.6.65": scene.V1664, "v1.7.0": scene.V1664, "v2.0.0": scene.V1664,
		"v1.6.64-rc1": scene.V1664,
		"v1.6.60":     scene.V1660, "1.6.60": scene.V1660, "v1.6.61": scene.V1660, "v1.6.63": scene.V1660,
		"v1.6.60-rc1": scene.V1660,
		"v1.6.58":     scene.V1658, "1.6.58": scene.V1658, "v1.6.59": scene.V1658, "v1.6.58-rc1": scene.V1658,
		"v1.6.57": scene.Legacy, "v1.6.55": scene.Legacy, "1.5.99": scene.Legacy, "0.0.1": scene.Legacy,
		// Not a release: everything, narrowed by what the daemon refuses.
		"": scene.Full, "v0.0.0-dev": scene.Full, "dev": scene.Full, "v1.6": scene.Full, "custom": scene.Full,
	} {
		if got := scene.FeaturesFor(v); got != want {
			t.Errorf("FeaturesFor(%q) = %+v, want %+v", v, got, want)
		}
	}
}

// Next is v1.6.64 with the name bar's chips, the dots block and the small stepper, and Full without the
// line card: the first release with #861, #863 and #864 is to get no more and no less.
func TestNextLevel(t *testing.T) {
	want := scene.V1664
	want.BarChips, want.Dots, want.SmallStepper = true, true, true
	if scene.Next != want {
		t.Errorf("Next = %+v, want %+v", scene.Next, want)
	}
	full := scene.Next
	full.CardLine = true
	if full != scene.Full {
		t.Errorf("Next with the line card = %+v, want Full %+v", full, scene.Full)
	}
	if scene.CardForm(scene.Next) != "" {
		t.Errorf("Next sends the card as a %q, want the regular card", scene.CardForm(scene.Next))
	}
}

// walkBlocks calls each on b and every block in it.
func walkBlocks(b api.Block, each func(api.Block)) {
	each(b)
	for _, c := range b.Children {
		walkBlocks(c, each)
	}
	for _, s := range b.Sections {
		for _, it := range s.Items {
			walkBlocks(it, each)
		}
	}
}

// Before v1.6.60 a scene has no list spacing and no checkbox icon: the checkboxes are box characters
// before the words again, which such a daemon draws a line tall. v1.6.58 keeps its colors.
func TestAdaptListSpacing(t *testing.T) {
	for _, name := range []string{"shopping-done-open"} { // the only checkboxes: a step's ingredients have none
		b, _ := page(t, name, 1280, 800, "en")
		icons := 0
		walkBlocks(b, func(x api.Block) {
			if x.Icon == scene.IconBoxOpen || x.Icon == scene.IconBoxChecked {
				icons++
			}
		})
		if icons == 0 {
			t.Fatalf("%s: no checkbox icon to adapt", name)
		}
		for _, f := range []scene.Features{scene.Legacy, scene.V1658} {
			a := scene.Adapt(b, f)
			boxes := 0
			walkBlocks(a, func(x api.Block) {
				switch {
				case x.Type == api.BlockList && x.Spacing != "":
					t.Errorf("%s %+v: a list with spacing %q", name, f, x.Spacing)
				case x.Icon == scene.IconBoxOpen || x.Icon == scene.IconBoxChecked:
					t.Errorf("%s %+v: a checkbox icon left on %s", name, f, x.ID)
				case x.Type == api.BlockText && (strings.HasPrefix(x.Text, scene.BoxOpen+" ") || strings.HasPrefix(x.Text, scene.BoxChecked+" ")):
					boxes++
				}
			})
			if boxes != icons {
				t.Errorf("%s %+v: %d boxes for %d checkbox icons", name, f, boxes, icons)
			}
			raw, _ := api.Marshal(a)
			if colored := bytes.Contains(raw, []byte(`"color"`)); colored != f.SectionColors && name == "shopping-done-open" {
				t.Errorf("%s %+v: colors %v", name, f, colored)
			}
		}
	}
}

func TestAdaptStripsColorsOnly(t *testing.T) {
	for _, c := range cases {
		for _, sc := range screens {
			b, _ := page(t, c.name, sc.w, sc.h, "en")
			before, _ := api.Marshal(b)
			legacy := scene.Adapt(b, scene.Legacy)
			after, _ := api.Marshal(b)
			if !bytes.Equal(before, after) {
				t.Fatalf("%s %s: Adapt changed the scene it was given", c.name, sc.name)
			}
			raw, _ := api.Marshal(legacy)
			if bytes.Contains(raw, []byte(`"color"`)) {
				t.Errorf("%s %s: a legacy scene still names a color", c.name, sc.name)
			}
			if full, _ := api.Marshal(scene.Adapt(b, scene.Full)); !bytes.Equal(full, before) {
				t.Errorf("%s %s: Adapt with every feature changed the scene", c.name, sc.name)
			}
			if err := api.ValidScene(api.OnPage, legacy, nil); err != nil {
				t.Errorf("%s %s: %v", c.name, sc.name, err)
			}
		}
	}
}

func TestRefusedForSpacing(t *testing.T) {
	for _, e := range []string{"a list has no spacing", "the list shop_a has no spacing"} {
		if !scene.RefusedForSpacing(api.Errorf(api.CodeBadRequest, "%s", e)) {
			t.Errorf("%q is not recognized", e)
		}
	}
	for _, err := range []error{nil, errors.New("too_large"), api.Errorf(api.CodeBadRequest, "a text has no spacing")} {
		if scene.RefusedForSpacing(err) {
			t.Errorf("%v is taken for a spacing refusal", err)
		}
	}
}

// Without the small stepper the servings stepper is sent at the default size, and nothing else of the
// page changes.
func TestAdaptSmallStepper(t *testing.T) {
	b, _ := page(t, "cook-0", 1280, 800, "en")
	size := func(x api.Block) string {
		st, ok := byID(x, scene.IDServings)
		if !ok || st.Type != api.BlockStepper {
			t.Fatalf("no servings stepper")
		}
		return st.Size
	}
	if size(b) != api.SizeSmall || size(scene.Adapt(b, scene.Full)) != api.SizeSmall {
		t.Error("the full feature set lost the small stepper")
	}
	for _, f := range []scene.Features{scene.V1660, scene.V1658, scene.Legacy} {
		a := scene.Adapt(b, f)
		if size(a) != "" {
			t.Errorf("%+v: the stepper is still %q", f, size(a))
		}
		if err := api.ValidScene(api.OnPage, a, nil); err != nil {
			t.Errorf("%+v: %v", f, err)
		}
	}
	noStep := scene.Full
	noStep.SmallStepper = false
	back := scene.Adapt(b, noStep)
	st, _ := back.Find(scene.IDServings)
	st.Size = api.SizeSmall
	before, _ := api.Marshal(b)
	if after, _ := api.Marshal(back); !bytes.Equal(before, after) {
		t.Error("adapting for no small stepper changed more than the stepper's size")
	}
}

func TestRefusedForStepperSize(t *testing.T) {
	for _, e := range []string{"the stepper servings has no size", "a stepper has no size"} {
		if !scene.RefusedForStepperSize(api.Errorf(api.CodeBadRequest, "%s", e)) {
			t.Errorf("%q not taken for a refused stepper size", e)
		}
	}
	for _, err := range []error{nil, errors.New("too_large"), api.Errorf(api.CodeBadRequest, "a list has no spacing"),
		api.Errorf(api.CodeBadRequest, "the stepper servings's size is one of small, body")} {
		if scene.RefusedForStepperSize(err) {
			t.Errorf("%v taken for a refused stepper size", err)
		}
	}
}

func TestRefusedForForm(t *testing.T) {
	err := api.Errorf(api.CodeBadRequest, `scene.set's arguments do not read: json: unknown field "form"`)
	if !scene.RefusedForForm(err) {
		t.Error("a daemon's refusal of the card's form is not recognized")
	}
	for _, err := range []error{nil, errors.New("too_large"), api.Errorf(api.CodeBadRequest, `scene.set's arguments do not read: json: unknown field "color"`)} {
		if scene.RefusedForForm(err) {
			t.Errorf("%v is taken for a form refusal", err)
		}
	}
	if scene.CardForm(scene.Full) != api.FormLine || scene.CardForm(scene.V1660) != "" || scene.FeaturesFor("v0.0.0-dev") != scene.Full {
		t.Error("the card's form does not follow the line card")
	}
}

func TestRefusedForColor(t *testing.T) {
	err := api.Errorf(api.CodeBadRequest, `scene.set's arguments do not read: json: unknown field "color"`)
	if !scene.RefusedForColor(err) {
		t.Error("the v1.6.55 refusal is not recognized")
	}
	if scene.RefusedForColor(errors.New("too_large")) || scene.RefusedForColor(nil) {
		t.Error("another error is taken for a color refusal")
	}
}

// TestExportCompat writes every case's page and card (a line card with its form where the level has
// it), at every screen and in both languages, as the scene.set the add-on sends a device of each feature
// level, to read with an older daemon's addonapi
// (its strict decoder and ValidScene): MEALS_COMPAT_OUT=dir go test ./internal/scene -run TestExportCompat.
func TestExportCompat(t *testing.T) {
	out := os.Getenv("MEALS_COMPAT_OUT")
	if out == "" {
		t.Skip("MEALS_COMPAT_OUT is not set")
	}
	levels := map[string]scene.Features{"legacy": scene.Legacy, "v1658": scene.V1658, "v1660": scene.V1660, "v1664": scene.V1664, "next": scene.Next, "full": scene.Full}
	n := 0
	for level, f := range levels {
		dir := filepath.Join(out, level)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			for _, sc := range screens {
				for _, lang := range []string{"en", "de"} {
					b, s := pageFor(t, c.name, sc.w, sc.h, lang, f)
					write := func(on, form string, root api.Block) {
						raw, err := api.Marshal(api.SceneSet{On: on, Form: form, Scene: scene.Adapt(root, f)})
						if err != nil {
							t.Fatal(err)
						}
						file := filepath.Join(dir, fmt.Sprintf("%s-%s-%s-%s.json", c.name, sc.name, lang, on))
						if err := os.WriteFile(file, raw, 0o644); err != nil {
							t.Fatal(err)
						}
						n++
					}
					write(api.OnPage, "", b)
					// The card as the add-on sends it at this level: a line, with its form, with the line
					// card (app.render), else the card.
					card, ok := scene.Card(s, lang)
					if f.CardLine {
						card, ok = scene.CardLine(s, lang)
					}
					if ok {
						write(api.OnCard, scene.CardForm(f), card)
					}
				}
			}
		}
	}
	t.Logf("wrote %d scenes under %s", n, out)
}
