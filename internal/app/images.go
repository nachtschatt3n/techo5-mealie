package app

import (
	"context"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/images"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/scene"
)

// ThumbRetry is how long a thumbnail that failed waits before it is fetched again.
const ThumbRetry = time.Minute

// ThumbsAtOnce is how many thumbnails are on their way at a time: they are read one after another, each
// within Options.ImageWait, and a page of the recipe list wants more than that leaves time for.
const ThumbsAtOnce = 4

// RecipeThumbsHeld is how many thumbnails are held for the recipe list: two pages of it, so that typing a
// search and taking a letter back does not read them again. The host holds 64 images of an add-on.
const RecipeThumbsHeld = 2 * model.RecipesCap

// syncImages puts the thumbnails the plan or the recipe list draws (at most six held for the plan,
// RecipeThumbsHeld for the list, the least recently wanted let go) and the recipe's photo, and lets the
// photo go 10 s after the page left Cooking.
func (a *App) syncImages() {
	if !a.screen {
		return
	}
	now := a.now()
	if v := a.m.View(); a.m.Shown() && (v == model.Plan || v == model.Recipes) {
		busy := 0
		for _, t := range a.thumbs {
			if t.busy {
				busy++
			}
		}
		wanted := map[string]bool{}
		for _, url := range a.m.PicturesWanted() {
			wanted[url] = true
			t := a.thumbs[url]
			if t == nil {
				t = &thumb{name: images.ThumbName(url)}
				a.thumbs[url] = t
			}
			t.used = now
			if busy < ThumbsAtOnce && !t.held && !t.busy && (t.failed.IsZero() || now.Sub(t.failed) >= ThumbRetry) {
				a.putThumb(url, t)
				busy++
			}
		}
		a.evictThumbs(wanted)
		// A thumbnail that failed and is not wanted now is forgotten once its wait is over: with a plan
		// whose photos all fail, swiping on would keep one for every recipe it ever showed.
		for url, t := range a.thumbs {
			if !wanted[url] && !t.held && !t.busy && now.Sub(t.failed) >= ThumbRetry {
				delete(a.thumbs, url)
			}
		}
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

// evictThumbs lets the thumbnails go that are held beyond six, or RecipeThumbsHeld, those not
// wanted now and used longest ago first.
func (a *App) evictThumbs(wanted map[string]bool) {
	held := 0
	for _, t := range a.thumbs {
		if t.held {
			held++
		}
	}
	most := model.ThumbsHeld
	if a.m.View() == model.Recipes {
		most = RecipeThumbsHeld
	}
	for held > most {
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

// image fetches the picture at url and prepares it for a box of w by h, one picture at a time for the
// whole add-on: a download is up to 8 MB and its decoding up to images.MaxPixels, and a few swipes
// through the plan start a worker for every thumbnail they pass. Waiting for its turn counts against
// ctx, so a worker for a page long gone gives up instead of fetching.
func (a *App) image(ctx context.Context, url string, w, h int) ([]byte, error) {
	select {
	case a.imageSlot <- struct{}{}:
		defer func() { <-a.imageSlot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	b, err := images.Fetch(ctx, url)
	if err != nil {
		return nil, err
	}
	return images.Prepare(b, w, h)
}

func (a *App) putThumb(url string, t *thumb) {
	t.busy = true
	a.spawn(func() func() {
		ctx, cancel := a.ctx(a.opt.ImageWait)
		defer cancel()
		b, err := a.image(ctx, url, images.ThumbSize, images.ThumbSize)
		return func() {
			t.busy = false
			if err == nil && a.thumbs[url] == t {
				pctx, pcancel := a.ctx(3 * time.Second)
				_, err = a.host.PutImage(pctx, t.name, b)
				pcancel()
			}
			if err != nil {
				t.failed = a.now()
				a.opt.Log.Info("mealie: a thumbnail could not be put", "kind", images.Kind(err))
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
		// Each try has its own ImageWait: an original that runs out of time leaves the smaller one its own.
		get := func(u string) ([]byte, error) {
			ctx, cancel := a.ctx(a.opt.ImageWait)
			defer cancel()
			return a.image(ctx, u, l.PhotoW, l.PhotoH)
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
				a.opt.Log.Info("mealie: the recipe's photo could not be put", "kind", images.Kind(err))
				// The placeholder stays; it is tried again after ThumbRetry, as a thumbnail is.
				a.photoFailed, a.photoFailedAt = url, a.now()
				return
			}
			a.photoURL = url
			a.m.SetPhoto(scene.PhotoName)
		}
	})
}
