// Command techo5-mealie is the TECHO5 Mealie add-on: Mealie's shopping list, meal plan and recipes on a
// Show's add-on page, with Home Assistant commands, as the native Meals page has them. The daemon starts
// it with TECHO5_ADDON_API set; it dials, says hello, and serves until the connection ends, then dials
// again, keeping what it remembers.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"
	_ "time/tzdata" // the zones, for the time_zone setting on a device whose zone files the add-on cannot read

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/app"
)

var version = "dev"

func main() {
	// A 2 MP WebP decodes to about 8 MB; keep the heap near the 48 MB the manifest declares.
	debug.SetMemoryLimit(32 << 20)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a := app.New(app.Options{StateDir: os.Getenv("TECHO5_ADDON_STATE"), Log: log})
	// The zone decides "today" (the plan, the card, show today): logged so a device where the add-on's
	// user cannot read the zone file (Go then uses UTC without a word) shows it.
	zone, offset := time.Now().Zone()
	log.Info("mealie: starting", "version", version, "zone", time.Local.String(), "abbrev", zone, "offset_s", offset)
	wait := time.Second
	for ctx.Err() == nil {
		c, err := api.Dial(ctx, "")
		if err != nil {
			log.Warn("mealie: the daemon did not answer", "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, 30*time.Second)
			continue
		}
		wait = time.Second
		screen := c.WatchScreen()
		err = a.Run(ctx, c, c.Welcome(), c.Events(), screen, c.Done())
		_ = c.Close()
		log.Info("mealie: the connection ended", "err", err, "why", c.Err())
	}
}
