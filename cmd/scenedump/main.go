// Command scenedump writes the add-on's page scenes for the visual comparison with the native Meals
// page: Shopping, Plan, Recipes, the Cooking overview and step 2, each for the Show 5 and the Show 8, from the
// parity fixtures, at the fixtures' clock (2026-11-23 09:30 UTC). The scenes are made by the add-on
// itself, against a made-up Mealie and a stand-in daemon, so they are what a device would be sent; the
// images it put go to images/, by name.
//
// -device-version is the TECHO5 release the stand-in daemon's welcome names, which decides what the
// add-on sends (scene.FeaturesFor): v1.6.55 for one whose scenes have no section
// colors; v1.6.58 for one with colors but no list spacing (v1.6.60); v1.6.64 for centered wide labels;
// v1.6.65 for the name bar's chips, the dots and the small stepper.
//
//	scenedump [-fixtures test/parity/fixtures] [-out out/addon-scenes] [-size show5|show8|portrait|all] [-lang en|de] [-device-version v1.6.60]
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/app"
	"github.com/nachtschatt3n/techo5-mealie/internal/fakemealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/hosttest"
	"github.com/nachtschatt3n/techo5-mealie/internal/layout"
	"github.com/nachtschatt3n/techo5-mealie/test/parity"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func main() {
	fixtures := flag.String("fixtures", "test/parity/fixtures", "the Mealie fixtures")
	out := flag.String("out", "out/addon-scenes", "where the scenes go")
	size := flag.String("size", "all", "show5, show8, portrait or all (show5 and show8)")
	lang := flag.String("lang", "en", "the screen's language")
	devVersion := flag.String("device-version", "v1.6.60", "the TECHO5 release the welcome names")
	flag.Parse()

	sizes := []string{"show5", "show8"}
	if *size != "all" {
		if _, ok := layout.Sizes[*size]; !ok {
			log.Fatalf("-size %s: not one of show5, show8, portrait, all", *size)
		}
		sizes = []string{*size}
	}
	if err := os.MkdirAll(filepath.Join(*out, "images"), 0o755); err != nil {
		log.Fatal(err)
	}
	for _, s := range sizes {
		scenes, images, err := Dump(os.DirFS(*fixtures), s, *lang, *devVersion)
		if err != nil {
			log.Fatalf("%s: %v", s, err)
		}
		names := make([]string, 0, len(scenes))
		for n := range scenes {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			// As the add-on puts it on the wire (addonapi.Marshal), indented for reading.
			raw, err := api.Marshal(api.SceneSet{On: api.OnPage, Scene: scenes[n]})
			if err != nil {
				log.Fatal(err)
			}
			var b bytes.Buffer
			_ = json.Indent(&b, raw, "", " ")
			file := filepath.Join(*out, fmt.Sprintf("addon-%s-%s.json", n, s))
			if err := os.WriteFile(file, append(b.Bytes(), '\n'), 0o644); err != nil {
				log.Fatal(err)
			}
			fmt.Println(file)
		}
		for n, b := range images {
			if err := os.WriteFile(filepath.Join(*out, "images", n+".jpg"), b, 0o644); err != nil {
				log.Fatal(err)
			}
		}
	}
}

// Dump drives the add-on, connected as to a device on release version, through the five pages on a screen of the size named and returns the page
// scene of each (shopping, plan, recipes, cook-0, cook-2) and the images it put.
func Dump(fsys fs.FS, size, lang, version string) (map[string]api.Block, map[string][]byte, error) {
	fake, err := fakemealie.NewFrom(fsys, "")
	if err != nil {
		return nil, nil, err
	}
	srv := fake.Start()
	defer srv.Close()

	clk := &clock{t: parity.Today}
	rec := hosttest.New()
	rec.Now = clk.Now
	quiet := slog.New(slog.NewTextHandler(logOut(), nil))
	a := app.New(app.Options{Now: clk.Now, Loc: time.UTC, Log: quiet})
	wh := layout.Sizes[size]
	a.Connect(rec, api.Welcome{API: 1, Addon: "techo5-mealie",
		Device:   api.Device{Family: "show", Width: wh[0], Height: wh[1], Language: lang, Version: version},
		Settings: map[string]any{"address": srv.URL, "token": fakemealie.Token, "keep_awake": true, "card": true}})
	settle := func() error {
		if !a.Drain(10 * time.Second) {
			return fmt.Errorf("the add-on did not settle")
		}
		return nil
	}
	scenes := map[string]api.Block{}
	grab := func(name string) error {
		if err := settle(); err != nil {
			return err
		}
		p, ok := rec.Page()
		if !ok {
			return fmt.Errorf("%s: no page", name)
		}
		scenes[name] = p
		return nil
	}
	screen := func(ev api.ScreenEvent) {
		clk.Add(time.Second)
		a.HandleScreen(ev)
	}
	touch := func(id string) {
		screen(api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: id, On: api.OnPage}})
	}
	screen(api.ScreenEvent{Event: api.EventScreenState, State: api.ScreenStateEvent{On: api.OnPage, Shown: true}})
	if err := grab("shopping"); err != nil {
		return nil, nil, err
	}
	touch("view_plan")
	if err := settle(); err != nil { // the thumbnails arrive after the plan
		return nil, nil, err
	}
	if err := grab("plan"); err != nil {
		return nil, nil, err
	}
	touch("view_recipes")
	if err := grab("recipes"); err != nil {
		return nil, nil, err
	}
	a.HandleEvent(command(1, "show", `{"page":"recipe","recipe":"tomato-soup"}`))
	if err := grab("cook-0"); err != nil {
		return nil, nil, err
	}
	touch("next")
	touch("next")
	if err := grab("cook-2"); err != nil {
		return nil, nil, err
	}
	// The images put, as the harness reads them: only those the scenes name.
	images := map[string][]byte{}
	all := rec.Images()
	for _, b := range scenes {
		for _, n := range b.Images() {
			if data, ok := all[n]; ok {
				images[n] = data
			}
		}
		for _, n := range rowImages(b) {
			if data, ok := all[n]; ok {
				images[n] = data
			}
		}
	}
	return scenes, images, nil
}

// rowImages is the names of the pictures list rows start with.
func rowImages(b api.Block) []string {
	var out []string
	var walk func(*api.Block)
	walk = func(x *api.Block) {
		if x.Type == api.BlockRow && x.Name != "" {
			out = append(out, x.Name)
		}
		for i := range x.Children {
			walk(&x.Children[i])
		}
		for s := range x.Sections {
			for i := range x.Sections[s].Items {
				walk(&x.Sections[s].Items[i])
			}
		}
	}
	walk(&b)
	return out
}

func command(call uint64, name, args string) api.Event {
	var m map[string]any
	_ = json.Unmarshal([]byte(args), &m)
	b, _ := json.Marshal(api.CommandEvent{Call: call, Command: name, Args: m, From: "action"})
	return api.Event{Event: api.EventCommand, Data: b}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// logOut is where the add-on's log goes: nowhere, unless SCENEDUMP_LOG is set.
func logOut() interface{ Write([]byte) (int, error) } {
	if os.Getenv("SCENEDUMP_LOG") != "" {
		return os.Stderr
	}
	return discard{}
}
