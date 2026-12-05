package app

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// manifest is what of addon.json the add-on API checks (the catalog's own parser is internal to the
// daemon; `make manifest` runs it).
type manifest struct {
	ID           string        `json:"id"`
	Version      string        `json:"version"`
	Command      []string      `json:"command"`
	Ports        []any         `json:"ports"`
	Root         bool          `json:"root"`
	MemoryMB     int           `json:"memory_mb"`
	API          int           `json:"api"`
	Capabilities []string      `json:"capabilities"`
	Commands     []api.Command `json:"commands"`
	Settings     api.Settings  `json:"settings"`
	Entities     []api.Entity  `json:"entities"`
}

func TestManifest(t *testing.T) {
	b, err := os.ReadFile("../../addon.json")
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if err := api.ValidCommands(m.Commands); err != nil {
		t.Error(err)
	}
	if err := m.Settings.Valid(); err != nil {
		t.Error(err)
	}
	if err := api.ValidEntities(m.Entities); err != nil {
		t.Error(err)
	}
	for _, c := range m.Capabilities {
		if !slices.Contains(api.Capabilities, c) {
			t.Errorf("capability %q", c)
		}
	}
	// No button entities: both commands need an argument.
	for _, c := range m.Commands {
		if c.NeedsNothing() {
			t.Errorf("%s would get a button", c.Name)
		}
	}
	if m.ID != "techo5-mealie" || !slices.Equal(m.Command, []string{"techo5-mealie"}) || m.API != api.Version || m.Root || len(m.Ports) != 0 || !m.Settings.Test {
		t.Errorf("manifest %+v", m)
	}
	// The entities the app sets are the ones declared, and their states are ones the daemon takes.
	for id, state := range map[string]any{"keep_awake": true, "shopping_list": "Weekly"} {
		e, ok := api.FindEntity(m.Entities, id)
		if !ok {
			t.Errorf("entity %s is not declared", id)
			continue
		}
		if err := e.CheckState(state); err != nil {
			t.Error(err)
		}
	}
	// The arguments the app reads pass the declaration.
	show, _ := api.FindCommand(m.Commands, "show")
	if err := show.CheckArgs(map[string]any{"page": "recipe", "recipe": "tomato-soup"}); err != nil {
		t.Error(err)
	}
	step, _ := api.FindCommand(m.Commands, "step")
	if err := step.CheckArgs(step.CoerceArgs(map[string]any{"step": 3.0})); err != nil {
		t.Error(err)
	}
}
