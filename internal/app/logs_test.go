package app

import (
	"bytes"
	"context"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/fakemealie"
)

// logBuf is a log the add-on and the Mealie client write to from several goroutines.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// captureDefault sends the package-level log (the Mealie client's) to buf for the test.
func captureDefault(t *testing.T, buf *logBuf) {
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(old) })
}

// noAddress fails the test when the log names the server: its address, its host and port, or its
// host, or holds the token.
func noAddress(t *testing.T, log, address string) {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{address, u.Host, u.Hostname(), fakemealie.Token} {
		if strings.Contains(log, s) {
			t.Errorf("the log holds %q:\n%s", s, log)
		}
	}
}

// A thumbnail or a photo that cannot be had is logged by the kind of failure only: never the
// picture's address, which is the Mealie server's.
func TestPictureFailuresLogNoAddress(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		serve      func(w http.ResponseWriter, q *http.Request) // the pictures' answer
		wait       time.Duration                                // ImageWait, when the answer outlasts it
	}{
		{name: "not found", kind: `kind="status 404"`, serve: func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "no such picture", http.StatusNotFound)
		}},
		{name: "another host", kind: `kind="status 302"`, serve: func(w http.ResponseWriter, q *http.Request) {
			http.Redirect(w, q, "http://pictures.example.invalid/x.webp", http.StatusFound)
		}},
		{name: "not a picture", kind: `kind="could not be decoded"`, serve: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write([]byte("<html>a sign-in page</html>"))
		}},
		{name: "hung up", kind: `kind="connection closed"`, serve: func(w http.ResponseWriter, _ *http.Request) {
			c, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = c.Close()
			}
		}},
		{name: "too slow", kind: `kind=timeout`, wait: 300 * time.Millisecond, serve: func(w http.ResponseWriter, q *http.Request) {
			select {
			case <-q.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, err := fakemealie.New("")
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				if strings.HasPrefix(q.URL.Path, "/api/media/") {
					tc.serve(w, q)
					return
				}
				fake.ServeHTTP(w, q)
			}))
			t.Cleanup(srv.Close)
			t.Cleanup(fake.Release)
			buf := &logBuf{}
			captureDefault(t, buf)
			r := newRig(t, rigOpt{log: buf, imageWait: tc.wait, settings: map[string]any{"address": srv.URL,
				"token": fakemealie.Token, "card": true, "card_from": 0.0, "card_until": 24.0}})
			r.shown(true)
			r.touch("view_plan")
			r.cmd("show", `{"page":"recipe","recipe":"lentil-curry"}`)
			r.clk.Add(time.Second)
			r.a.Tick()
			r.drain()
			log := buf.String()
			for _, want := range []string{
				`msg="mealie: a thumbnail could not be put" ` + tc.kind,
				`msg="mealie: the recipe's photo could not be put" ` + tc.kind,
			} {
				if !strings.Contains(log, want) {
					t.Errorf("the log lacks %s:\n%s", want, log)
				}
			}
			noAddress(t, log, srv.URL)
		})
	}
}

// A server the add-on cannot reach at all, and one with a certificate it signed itself: the log says
// which kind of failure only, and Test says what to do about the certificate.
func TestServerFailuresLogNoAddress(t *testing.T) {
	buf := &logBuf{}
	captureDefault(t, buf)

	// Signed by itself. Its own handshake errors go elsewhere: they are the server's log, not the add-on's.
	tlsSrv := httptest.NewUnstartedServer(http.NotFoundHandler())
	tlsSrv.Config.ErrorLog = log.New(io.Discard, "", 0)
	tlsSrv.StartTLS()
	t.Cleanup(tlsSrv.Close)
	if ok, says := Status(context.Background(), tlsSrv.URL, fakemealie.Token); ok || says != NoCertificate {
		t.Errorf("Test of a self-signed server: %v %q, want %q", ok, says, NoCertificate)
	}
	r := newRig(t, rigOpt{log: buf, settings: map[string]any{"address": tlsSrv.URL, "token": fakemealie.Token, "card": true,
		"card_from": 0.0, "card_until": 24.0}})
	r.shown(true)
	r.a.Tick()
	r.drain()
	logged := buf.String()
	if !strings.Contains(logged, `kind="certificate from an unknown authority (self-signed?)"`) {
		t.Errorf("the log does not say the certificate:\n%s", logged)
	}
	noAddress(t, logged, tlsSrv.URL)

	// A port nobody listens on.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + l.Addr().String()
	_ = l.Close()
	buf2 := &logBuf{}
	captureDefault(t, buf2)
	if ok, says := Status(context.Background(), closed, fakemealie.Token); ok || says != "not reachable" {
		t.Errorf("Test of a closed port: %v %q", ok, says)
	}
	q := newRig(t, rigOpt{log: buf2, settings: map[string]any{"address": closed, "token": fakemealie.Token, "card": true,
		"card_from": 0.0, "card_until": 24.0}})
	q.shown(true)
	q.a.Tick()
	q.drain()
	logged = buf2.String()
	if !strings.Contains(logged, `msg="mealie: no answer"`) {
		t.Errorf("no failure logged:\n%s", logged)
	}
	noAddress(t, logged, closed)
}
