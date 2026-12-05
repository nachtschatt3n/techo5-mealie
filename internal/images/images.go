// Package images fetches a recipe's picture from Mealie and makes it something the daemon takes by
// image.put: decoded (JPEG, PNG or WebP), cut to the box's shape from the middle, made no larger than the
// box, and written as a JPEG of at most 256 KB and 1280 by 800 pixels.
package images

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/jpeg"
	_ "image/png" // Mealie's pictures, and the fake's
	"io"
	"net/http"
	"strings"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // Mealie serves WebP

	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
)

// Limits on what is fetched and decoded: a picture's bytes, and its pixels (the native page's 4 MP for
// the original; min-original is about 2 MP).
const (
	MaxFetch  = 8 << 20
	MaxPixels = 4_200_000
)

// ErrTooBig is a picture with more pixels than MaxPixels.
var ErrTooBig = errors.New("images: the picture has too many pixels")

// Error is a picture that could not be had or used, by the kind of failure only. An error from the
// transport names the address it fetched, and a picture's address is the Mealie server's, which stays
// out of the log, as the Mealie client keeps it out (mealie.FailKind).
type Error struct{ Kind string }

func (e *Error) Error() string { return "images: " + e.Kind }

// Kind is what the log says of err, a picture's failure from Fetch, Prepare or the daemon's image.put:
// never the picture's address.
func Kind(err error) string {
	var e *Error
	var refused *api.Error
	switch {
	case err == nil:
		return ""
	case errors.As(err, &e):
		return e.Kind
	case errors.Is(err, ErrTooBig):
		return "too many pixels"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &refused):
		// The daemon's own refusal: it was given a name and the JPEG, never the address.
		return "refused by the device: " + refused.Code
	}
	return "other"
}

var client = &http.Client{
	Timeout: 15 * time.Second,
	// Only the same host: a picture needs no token and none is sent, but a hop elsewhere is not followed.
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

// Fetch is the picture at url, read without the token (Mealie's pictures need none). Its errors are an
// *Error, ctx's own error, never one that carries url.
func Fetch(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, &Error{Kind: "not an address"}
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Error{Kind: mealie.FailKind(err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &Error{Kind: fmt.Sprintf("status %d", resp.StatusCode)}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxFetch+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Error{Kind: mealie.FailKind(err)}
	}
	if len(b) > MaxFetch {
		return nil, &Error{Kind: "more than 8 MB"}
	}
	return b, nil
}

// Prepare makes picture b fit a box w by h: cut from its middle to the box's shape, scaled down to the
// box (never up), within the daemon's 1280 by 800, as a JPEG of at most api.MaxImage bytes. A decoder
// that panics on a broken picture gives an error instead: Prepare runs in a goroutine of its own, where a
// panic would end the add-on.
func Prepare(b []byte, w, h int) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, &Error{Kind: "could not be decoded"}
		}
	}()
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, &Error{Kind: "could not be decoded"}
	}
	// In 64 bits: on the Show's 32-bit ARM, 50000 by 50000 wraps negative in an int.
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, ErrTooBig
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, &Error{Kind: "could not be decoded"}
	}
	crop := centerCrop(src.Bounds(), w, h)
	tw, th := fit(crop.Dx(), crop.Dy(), w, h)
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
	for _, q := range []int{82, 70, 60, 50, 40} {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		if buf.Len() <= api.MaxImage {
			out := buf.Bytes()
			if err := api.ImageBytes(out); err != nil {
				return nil, err
			}
			return out, nil
		}
	}
	return nil, &Error{Kind: "does not fit in 256 KB"}
}

// centerCrop is the largest rectangle of r's middle with w:h's shape.
func centerCrop(r image.Rectangle, w, h int) image.Rectangle {
	if w <= 0 || h <= 0 {
		return r
	}
	rw, rh := r.Dx(), r.Dy()
	if rw*h > rh*w { // wider than the box: cut the sides
		cw := rh * w / h
		x := r.Min.X + (rw-cw)/2
		return image.Rect(x, r.Min.Y, x+cw, r.Max.Y)
	}
	ch := rw * h / w
	y := r.Min.Y + (rh-ch)/2
	return image.Rect(r.Min.X, y, r.Max.X, y+ch)
}

// fit is a w by h picture made no larger than the box bw by bh, nor than the daemon's 1280 by 800
// either way up, keeping its shape.
func fit(w, h, bw, bh int) (int, int) {
	if bw <= 0 || bh <= 0 {
		bw, bh = w, h
	}
	long, short := api.MaxImageLong, api.MaxImageShort
	if bh > bw {
		long, short = short, long
	}
	bw, bh = min(bw, long), min(bh, short)
	s := min(1, min(float64(bw)/float64(w), float64(bh)/float64(h)))
	return max(1, int(float64(w)*s+0.5)), max(1, int(float64(h)*s+0.5))
}

// ThumbName is the name a thumbnail at url is put under: t_ and a hash of the address, a name the
// daemon takes (lowercase letters, digits and underscores).
func ThumbName(url string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(url))
	return fmt.Sprintf("t_%012x", h.Sum64()&0xffffffffffff)
}

// ThumbSize is the square a thumbnail is cut to: native's mealsPlanThumb, 72 units. The daemon draws an
// image block at its own pixels at the screen's scale (72 on a Show 5, 96 on a Show 8), so 72 pixels are
// 72 units on every screen.
const ThumbSize = 72
