package images

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
	"golang.org/x/image/webp"
)

func picture(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			// Noise-like, so the JPEG has something to hold.
			img.SetRGBA(x, y, color.RGBA{uint8(x*7 ^ y*13), uint8(x*y + y), uint8(x ^ y), 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestPrepare(t *testing.T) {
	for _, c := range []struct {
		w, h, bw, bh int
		ww, wh       int
	}{
		{2000, 1000, 493, 277, 493, 277}, // a Show 8's overview box, cut to 16:9
		{400, 300, 493, 277, 400, 224},   // never scaled up
		{1800, 1800, 96, 96, 96, 96},     // a thumbnail
		{1600, 1000, 1600, 1000, 1280, 800},
	} {
		out, err := Prepare(picture(c.w, c.h), c.bw, c.bh)
		if err != nil {
			t.Fatalf("%v: %v", c, err)
		}
		w, h, err := api.ImageDimensions(out)
		if err != nil || w != c.ww || h != c.wh || len(out) > api.MaxImage {
			t.Errorf("%v: %dx%d, %d bytes, %v", c, w, h, len(out), err)
		}
	}
	if _, err := Prepare(picture(2100, 2100), 100, 100); err != ErrTooBig {
		t.Errorf("4.4 MP: %v", err)
	}
	if _, err := Prepare([]byte("not a picture"), 10, 10); err == nil {
		t.Error("garbage prepared")
	}
}

// A JPEG whose frame header says 50000 by 50000: 2.5 billion pixels, past an int on 32-bit ARM, is too
// big and never decoded.
func TestPrepareHugeHeader(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	sof := bytes.Index(b, []byte{0xff, 0xc0})
	if sof < 0 {
		t.Fatal("no SOF0")
	}
	// FF C0, length (2), precision (1), height (2), width (2).
	b[sof+5], b[sof+6] = 50000>>8, 50000&0xff
	b[sof+7], b[sof+8] = 50000>>8, 50000&0xff
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Width != 50000 || cfg.Height != 50000 {
		t.Fatalf("crafted header: %+v %v", cfg, err)
	}
	if _, err := Prepare(b, 100, 100); err != ErrTooBig {
		t.Errorf("50000x50000: %v", err)
	}
}

func TestThumbName(t *testing.T) {
	a := ThumbName("http://m/api/media/recipes/id-a/images/tiny-original.webp?v=1")
	b := ThumbName("http://m/api/media/recipes/id-b/images/tiny-original.webp?v=1")
	if !api.ValidName(a) || a == b || a != ThumbName("http://m/api/media/recipes/id-a/images/tiny-original.webp?v=1") {
		t.Errorf("%s %s", a, b)
	}
}

// WebP is decoded (x/image/webp is linked in through the blank import).
func TestWebPRegistered(t *testing.T) {
	_ = webp.Decode
	if _, _, err := image.DecodeConfig(bytes.NewReader([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "))); err == image.ErrFormat {
		t.Error("WebP is not a registered format")
	}
}

// Fetch's errors never carry the picture's address, which is the Mealie server's: the log says Kind.
func TestFetchErrorsHoldNoAddress(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + l.Addr().String() + "/api/media/recipes/x/images/original.webp"
	_ = l.Close()
	self := httptest.NewUnstartedServer(http.NotFoundHandler())
	self.Config.ErrorLog = log.New(io.Discard, "", 0)
	self.StartTLS()
	defer self.Close()
	missing := httptest.NewServer(http.NotFoundHandler())
	defer missing.Close()
	for _, tc := range []struct{ url, kind string }{
		{closed, "dial: connect: connection refused"},
		{self.URL + "/x.webp", "certificate from an unknown authority (self-signed?)"},
		{missing.URL + "/x.webp", "status 404"},
		{"http://bad host/x", "not an address"},
	} {
		_, err := Fetch(context.Background(), tc.url)
		if err == nil {
			t.Fatalf("%s: fetched", tc.url)
		}
		u, _ := url.Parse(tc.url)
		host := "bad host"
		if u != nil {
			host = u.Host
		}
		if strings.Contains(err.Error(), host) {
			t.Errorf("the error names the address: %v", err)
		}
		if got := Kind(err); got != tc.kind {
			t.Errorf("%s: kind %q, want %q", tc.url, got, tc.kind)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Fetch(ctx, missing.URL+"/x.webp"); Kind(err) != "canceled" {
		t.Errorf("canceled: %v, kind %q", err, Kind(err))
	}
	if got := Kind(api.Errorf(api.CodeTooLarge, "image too large")); got != "refused by the device: too_large" {
		t.Errorf("the device's refusal: %q", got)
	}
}
