package app

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

// The welcome does not say whether the device is on a 24-hour clock, only the screen's language: an
// English Show on a 24-hour clock says "updated 00:42", as native does, unless the clock
// setting asks for 12 hours; an en-US tag is 12-hour by itself.
func TestClockSetting(t *testing.T) {
	a := New(Options{Loc: time.UTC, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	a.tag = "en"
	a.applySettings(map[string]any{}, true)
	if a.m.Hour12 || a.m.Snapshot("").Hour12 {
		t.Fatal("an English screen with no clock setting is on a 12-hour clock")
	}
	a.applySettings(map[string]any{"clock": "12h"}, false)
	if !a.m.Snapshot("").Hour12 {
		t.Fatal("clock 12h is not 12-hour")
	}
	a.applySettings(map[string]any{"clock": "auto"}, false)
	if a.m.Hour12 {
		t.Fatal("clock auto on en is 12-hour")
	}
	a.tag = "en-US"
	a.applySettings(map[string]any{"clock": "auto"}, false)
	if !a.m.Hour12 {
		t.Fatal("clock auto on en-US is 24-hour")
	}
	a.applySettings(map[string]any{"clock": "24h"}, false)
	if a.m.Hour12 {
		t.Fatal("clock 24h is 12-hour")
	}
}
