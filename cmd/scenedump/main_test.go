package main

import (
	"io/fs"
	"strings"
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/hosttest"
	"github.com/nachtschatt3n/techo5-mealie/test/parity"
)

func TestDump(t *testing.T) {
	sub, _ := fs.Sub(parity.FS, "fixtures")
	for _, run := range []struct{ size, version string }{{"show5", "v1.6.60"}, {"show8", "v1.6.60"}, {"show8", "v1.6.58"}, {"show8", "v1.6.55"}} {
		size := run.size
		scenes, images, err := Dump(sub, size, "en", run.version)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"shopping": "5 to buy", "plan": "Tomorrow", "cook-0": "Start", "cook-2": "Step 2 of 3"}
		for name, words := range want {
			b, ok := scenes[name]
			if !ok {
				t.Fatalf("%s: no %s", size, name)
			}
			if err := api.ValidScene(api.OnPage, b, nil); err != nil {
				t.Errorf("%s %s: %v", size, name, err)
			}
			if raw, _ := api.Marshal(b); run.version == "v1.6.55" && strings.Contains(string(raw), `"color"`) {
				t.Errorf("%s %s for v1.6.55 names a section color", size, name)
			}
			if !hosttest.Has(b, words) {
				t.Errorf("%s %s lacks %q", size, name, words)
			}
		}
		if len(images) == 0 {
			t.Errorf("%s: no images", size)
		}
		for n, b := range images {
			if err := api.ImageBytes(b); err != nil {
				t.Errorf("%s: %v", n, err)
			}
		}
	}
}
