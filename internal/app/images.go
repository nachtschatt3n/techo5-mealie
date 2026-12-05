package app

import (
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/images"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
)

// ThumbRetry is how long a thumbnail that failed waits before it is fetched again.
const ThumbRetry = time.Minute

// syncImages puts the thumbnails the plan draws (at most six held, the least recently wanted let go)
// and the recipe's photo, and lets the photo go 10 s after the page left Cooking.
func (a *App) syncImages() {
	if !a.screen {
		return
	}
	now := a.now()
	if a.m.Shown() && a.m.View() == model.Plan {
		wanted := map[string]bool{}
		for _, e := range a.m.ThumbsWanted() {
			wanted[e.Thumb] = true
			t := a.thumbs[e.Thumb]
			if t == nil {
				t = &thumb{name: images.ThumbName(e.Thumb)}
				a.thumbs[e.Thumb] = t
			}
			t.used = now
			if !t.held && !t.busy && (t.failed.IsZero() || now.Sub(t.failed) >= ThumbRetry) {
				a.putThumb(e.Thumb, t)
			}
		}
		a.evictThumbs(wanted)
	}

	url, fallback := a.m.PhotoWanted()
	switch {
	case url != "" && url == a.photoFailed && now.Sub(a.photoFailedAt) < ThumbRetry:
	case url != "" && url == a.photoURL:
		a.photoUnwanted = time.Time{}
		if a.m.Photo() == "" {
			a.m.SetPhoto(scene.PhotoName)
		}
	case url != "" && !a.photoBusy:
		a.putPhoto(url, fallback)
	case url == "" && a.photoURL != "":
		if a.photoUnwanted.IsZero() {
			a.photoUnwanted = now
		}
		if now.Sub(a.photoUnwanted) >= model.PhotoKeep {
			ctx, cancel := a.ctx(2 * time.Second)
			_, _ = a.host.DropImage(ctx, scene.PhotoName)
			cancel()
			a.photoURL, a.photoUnwanted = "", time.Time{}
			a.m.SetPhoto("")
		}
	}
}

// evictThumbs lets the thumbnails go that are held beyond six, those not wanted now and used longest
// ago first.
func (a *App) evictThumbs(wanted map[string]bool) {
	held := 0
	for _, t := range a.thumbs {
		if t.held {
			held++
		}
	}
	for held > model.ThumbsHeld {
		var oldURL string
		var old *thumb
		for url, t := range a.thumbs {
			if t.held && !wanted[url] && (old == nil || t.used.Before(old.used)) {
				oldURL, old = url, t
			}
		}
		if old == nil {
			return
		}
		ctx, cancel := a.ctx(2 * time.Second)
		_, _ = a.host.DropImage(ctx, old.name)
		cancel()
		old.held = false
		a.m.SetThumb(oldURL, "")
		delete(a.thumbs, oldURL)
		held--
	}
}

func (a *App) putThumb(url string, t *thumb) {
	t.busy = true
	a.spawn(func() func() {
		ctx, cancel := a.ctx(15 * time.Second)
		defer cancel()
		b, err := images.Fetch(ctx, url)
		if err == nil {
			b, err = images.Prepare(b, images.ThumbSize, images.ThumbSize)
		}
		return func() {
			t.busy = false
			if err == nil && a.thumbs[url] == t {
				pctx, pcancel := a.ctx(3 * time.Second)
				_, err = a.host.PutImage(pctx, t.name, b)
				pcancel()
			}
			if err != nil {
				t.failed = a.now()
				a.opt.Log.Info("mealie: a thumbnail could not be put", "err", err)
				return
			}
			if a.thumbs[url] == t {
				t.held = true
				a.m.SetThumb(url, t.name)
			}
		}
	})
}

func (a *App) putPhoto(url, fallback string) {
	a.photoBusy = true
	l := a.m.Layout
	a.spawn(func() func() {
		ctx, cancel := a.ctx(15 * time.Second)
		defer cancel()
		get := func(u string) ([]byte, error) {
			b, err := images.Fetch(ctx, u)
			if err == nil {
				b, err = images.Prepare(b, l.PhotoW, l.PhotoH)
			}
			return b, err
		}
		// The original, and min-original when it cannot be had or used (a phone's 12 MP photo is more
		// than images.MaxPixels): the smaller one fits the box all the same.
		b, err := get(url)
		if err != nil && fallback != "" {
			b, err = get(fallback)
		}
		return func() {
			a.photoBusy = false
			if u, _ := a.m.PhotoWanted(); u != url {
				// Not wanted any more (A, then B, then A again while B's was read): put, it would show on
				// the page of the recipe open now. That one's is put on the next settle.
				return
			}
			if err == nil {
				pctx, pcancel := a.ctx(3 * time.Second)
				_, err = a.host.PutImage(pctx, scene.PhotoName, b)
				pcancel()
			}
			if err != nil {
				a.opt.Log.Info("mealie: the recipe's photo could not be put", "err", err)
				// The placeholder stays; it is tried again after ThumbRetry, as a thumbnail is.
				a.photoFailed, a.photoFailedAt = url, a.now()
				return
			}
			a.photoURL = url
			a.m.SetPhoto(scene.PhotoName)
		}
	})
}
