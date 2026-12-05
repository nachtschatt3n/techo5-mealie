package scene

import (
	"reflect"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Patch is one scene.patch: the block of ID replaced by Block.
type Patch struct {
	ID    string
	Block api.Block
}

// MaxPatches is the most patches sent for one change; more is a scene.set.
const MaxPatches = 12

// Diff is the patches that turn scene a into b, by the ids of the smallest blocks that differ, so the
// lists keep their scroll; ok is false when they differ outside any block with an id, or in more than
// MaxPatches places, and the scene is to be set whole.
func Diff(a, b api.Block) ([]Patch, bool) {
	var out []Patch
	if !diff(&a, &b, &out) || len(out) > MaxPatches {
		return nil, false
	}
	return out, true
}

func diff(a, b *api.Block, out *[]Patch) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	if sameShape(a, b) {
		var mine []Patch
		ok := true
		for i := range a.Bar {
			if !diff(&a.Bar[i], &b.Bar[i], &mine) {
				ok = false
				break
			}
		}
		for i := 0; ok && i < len(a.Children); i++ {
			if !diff(&a.Children[i], &b.Children[i], &mine) {
				ok = false
				break
			}
		}
		for s := 0; ok && s < len(a.Sections); s++ {
			for i := range a.Sections[s].Items {
				if !diff(&a.Sections[s].Items[i], &b.Sections[s].Items[i], &mine) {
					ok = false
					break
				}
			}
		}
		if ok {
			*out = append(*out, mine...)
			return true
		}
	}
	if a.ID != "" && a.ID == b.ID {
		*out = append(*out, Patch{ID: a.ID, Block: b.Clone()})
		return true
	}
	return false
}

// sameShape is whether a and b are alike but for what their children, items and name bar chips are: the
// same fields, as many children and bar chips, and sections with the same headings and colors and as
// many items.
func sameShape(a, b *api.Block) bool {
	x, y := *a, *b
	x.Children, y.Children, x.Sections, y.Sections, x.Bar, y.Bar = nil, nil, nil, nil, nil, nil
	if !reflect.DeepEqual(x, y) || len(a.Children) != len(b.Children) || len(a.Sections) != len(b.Sections) ||
		len(a.Bar) != len(b.Bar) {
		return false
	}
	for i := range a.Sections {
		sa, sb := a.Sections[i], b.Sections[i]
		if sa.Heading != sb.Heading || sa.Color != sb.Color || len(sa.Items) != len(sb.Items) {
			return false
		}
	}
	return true
}

// Check is a page or card scene checked as the device checks it, plus the add-on's own budget: within
// 64 KB, 500 blocks, 12 deep, 32 images (ValidScene counts all of them).
func Check(on string, root api.Block) error { return api.ValidScene(on, root, nil) }

// CheckCard is Check for the card in form (CardForm).
func CheckCard(form string, root api.Block) error {
	return api.ValidSceneForm(api.OnCard, form, root, nil)
}
