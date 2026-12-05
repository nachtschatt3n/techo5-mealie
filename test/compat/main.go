// Command compat reads the scenes TestExportCompat writes with a TECHO5 release's own add-on API: its
// strict decoder (addonapi.Unmarshal) and ValidScene, as that release's daemon reads a scene.set. It is
// its own module so that it can require the release (go.mod) while the add-on builds against a newer
// commit. Every level up to the release's must be taken whole; the levels above it are counted, as
// what the add-on narrows by refusal on an unstamped build.
//
//	MEALS_COMPAT_OUT=$PWD/out/compat go test ./internal/scene -run TestExportCompat
//	cd test/compat && go run . -dir ../../out/compat -taken legacy,v1658,v1660,v1664
//
// CI also runs it against a build with the #720 changes a release does not have yet (a go mod edit
// -replace to its checkout), with next among the levels taken.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func main() {
	dir := flag.String("dir", "out/compat", "the folder TestExportCompat wrote, a folder per level")
	taken := flag.String("taken", "legacy,v1658,v1660,v1664", "the levels the release must take whole")
	flag.Parse()
	must := map[string]bool{}
	for _, l := range strings.Split(*taken, ",") {
		must[strings.TrimSpace(l)] = true
	}
	levels, err := os.ReadDir(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "compat:", err)
		os.Exit(2)
	}
	failed, seen := false, map[string]bool{}
	for _, lv := range levels {
		if !lv.IsDir() {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(*dir, lv.Name(), "*.json"))
		sort.Strings(files)
		var refused []string
		for _, f := range files {
			if err := check(f); err != nil {
				refused = append(refused, fmt.Sprintf("%s: %v", filepath.Base(f), err))
			}
		}
		seen[lv.Name()] = true
		fmt.Printf("%-7s %d scenes, %d refused\n", lv.Name(), len(files), len(refused))
		if must[lv.Name()] && (len(refused) > 0 || len(files) == 0) {
			failed = true
			for _, r := range refused {
				fmt.Println("  refused:", r)
			}
		}
	}
	for l := range must {
		if !seen[l] {
			fmt.Println("compat: no scenes for", l)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}

// check reads one scene.set as the release's daemon does.
func check(file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var s api.SceneSet
	if err := api.Unmarshal(b, &s); err != nil {
		return err
	}
	return api.ValidScene(s.On, s.Scene, nil)
}
