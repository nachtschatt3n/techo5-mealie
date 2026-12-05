package app

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/model"
)

// What the setup page sends is read leniently: a value of the wrong type, out of range or not whole
// is its default, an address Mealie can't be reached at is "not set up" rather than a guess, and the
// card is never on for a device without a screen.
func TestSettingsAreReadLeniently(t *testing.T) {
	for _, tc := range []struct {
		name   string
		screen bool
		v      map[string]any
		check  func(model.Config) bool
	}{
		{"empty: the defaults", true, map[string]any{},
			func(c model.Config) bool {
				return !c.Set() && c.Card && c.KeepAwake && c.CardFrom == model.DefaultCardFrom && c.CardUntil == model.DefaultCardUntil
			}},
		{"address and token, trimmed", true, map[string]any{"address": "  http://mealie.lan:9000/ ", "token": " t0k "},
			func(c model.Config) bool { return c.Set() && c.URL == "http://mealie.lan:9000" && c.Token == "t0k" }},
		{"an address that is not http(s)", true, map[string]any{"address": "ftp://mealie.lan", "token": "t"},
			func(c model.Config) bool { return !c.Set() && c.BadAddress }},
		{"a token but no address", true, map[string]any{"token": "t"},
			func(c model.Config) bool { return !c.Set() && !c.BadAddress }},
		{"hours as the setup page sends them (float64)", true, map[string]any{"card_from": 6.0, "card_until": 9.0},
			func(c model.Config) bool { return c.CardFrom == 6 && c.CardUntil == 9 }},
		{"hours as ints", true, map[string]any{"card_from": 0, "card_until": 24},
			func(c model.Config) bool { return c.CardFrom == 0 && c.CardUntil == 24 }},
		{"hours out of range, not whole or not numbers", true,
			map[string]any{"card_from": -1.0, "card_until": 24.5},
			func(c model.Config) bool {
				return c.CardFrom == model.DefaultCardFrom && c.CardUntil == model.DefaultCardUntil
			}},
		{"an hour with a fraction", true, map[string]any{"card_from": 12.5, "card_until": "20"},
			func(c model.Config) bool {
				return c.CardFrom == model.DefaultCardFrom && c.CardUntil == model.DefaultCardUntil
			}},
		{"the card off", true, map[string]any{"card": false},
			func(c model.Config) bool { return !c.Card }},
		{"the card asked for on a device without a screen", false, map[string]any{"card": true},
			func(c model.Config) bool { return !c.Card }},
		{"keep awake off; a flag of the wrong type is its default", true, map[string]any{"keep_awake": false, "card": "no"},
			func(c model.Config) bool { return !c.KeepAwake && c.Card }},
		{"the list, trimmed", true, map[string]any{"list": "  Weekly "},
			func(c model.Config) bool { return c.List == "Weekly" }},
	} {
		a := New(Options{Loc: time.UTC, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		a.screen = tc.screen
		a.applySettings(tc.v, true)
		if c := a.m.Config(); !tc.check(c) {
			t.Errorf("%s: %+v", tc.name, redacted(c))
		}
	}
}

// redacted is c without its token, for a failure message.
func redacted(c model.Config) model.Config {
	if c.Token != "" {
		c.Token = "(set)"
	}
	return c
}
