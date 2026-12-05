package app

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

// A device whose zone file the add-on cannot read starts it in UTC; the time_zone setting puts the
// plan's "today" and the clock times back in local time, and an unknown name keeps the device's.
func TestTimeZoneSetting(t *testing.T) {
	a := New(Options{Loc: time.UTC, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	a.applySettings(map[string]any{"time_zone": "Europe/Berlin"}, true)
	if a.opt.Loc.String() != "Europe/Berlin" || a.m.Loc.String() != "Europe/Berlin" {
		t.Fatalf("zone = %s / %s, want Europe/Berlin", a.opt.Loc, a.m.Loc)
	}
	a.applySettings(map[string]any{"time_zone": "Mars/Olympus"}, false)
	if a.m.Loc.String() != "UTC" {
		t.Fatalf("unknown zone: %s, want the device's (UTC)", a.m.Loc)
	}
	a.applySettings(map[string]any{"time_zone": ""}, false)
	if a.m.Loc.String() != "UTC" {
		t.Fatalf("empty: %s, want UTC", a.m.Loc)
	}
}
