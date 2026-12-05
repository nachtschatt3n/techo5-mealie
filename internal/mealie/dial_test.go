package mealie

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// fakeNames stands in for the network's lookups: each call takes the next answer, the last one repeating.
func fakeNames(t *testing.T, answers ...func(host string) ([]string, error)) *int {
	t.Helper()
	old, oldKnown := lookup, known
	known = &names{last: map[string][]string{}, stale: map[string]bool{}}
	calls := 0
	lookup = func(_ context.Context, host string) ([]string, error) {
		a := answers[min(calls, len(answers)-1)]
		calls++
		return a(host)
	}
	t.Cleanup(func() { lookup, known = old, oldKnown })
	return &calls
}

func found(addrs ...string) func(string) ([]string, error) {
	return func(string) ([]string, error) { return addrs, nil }
}

func timedOut(host string) ([]string, error) {
	return nil, &net.DNSError{Err: "i/o timeout", Name: host, IsTimeout: true}
}

func noSuchName(host string) ([]string, error) {
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func TestResolveKeepsTheLastAddresses(t *testing.T) {
	fakeNames(t, found("192.0.2.7"), timedOut)
	ctx := context.Background()
	if got, err := known.resolve(ctx, "mealie.test"); err != nil || len(got) != 1 || got[0] != "192.0.2.7" {
		t.Fatalf("first lookup = %v, %v", got, err)
	}
	got, err := known.resolve(ctx, "mealie.test")
	if err != nil || len(got) != 1 || got[0] != "192.0.2.7" {
		t.Fatalf("a lookup that timed out = %v, %v, want the last addresses", got, err)
	}
	if !known.stale["mealie.test"] {
		t.Error("not marked as reached at its last addresses")
	}
}

func TestResolveRecoversAfterAFailedLookup(t *testing.T) {
	fakeNames(t, found("192.0.2.7"), timedOut, found("192.0.2.8"))
	ctx := context.Background()
	for range 2 {
		known.resolve(ctx, "mealie.test")
	}
	got, err := known.resolve(ctx, "mealie.test")
	if err != nil || got[0] != "192.0.2.8" {
		t.Fatalf("lookup after recovering = %v, %v", got, err)
	}
	if known.stale["mealie.test"] {
		t.Error("still marked stale after a lookup worked")
	}
}

func TestResolveFailsWithNothingToFallBackOn(t *testing.T) {
	fakeNames(t, timedOut)
	_, err := known.resolve(context.Background(), "mealie.test")
	var dns *net.DNSError
	if !errors.As(err, &dns) || !dns.IsTimeout {
		t.Fatalf("err = %v, want the lookup's timeout", err)
	}
}

func TestResolveTrustsANameThatDoesNotExist(t *testing.T) {
	fakeNames(t, found("192.0.2.7"), noSuchName)
	ctx := context.Background()
	known.resolve(ctx, "mealie.test")
	if got, err := known.resolve(ctx, "mealie.test"); err == nil {
		t.Fatalf("got %v, want the server's answer that the name does not exist", got)
	}
}

func TestResolveLeavesAddressesAlone(t *testing.T) {
	calls := fakeNames(t, timedOut)
	got, err := known.resolve(context.Background(), "192.0.2.9")
	if err != nil || got[0] != "192.0.2.9" || *calls != 0 {
		t.Fatalf("got %v, %v after %d lookups", got, err, *calls)
	}
}

// A request still goes through when the name's lookup times out after it was found once.
func TestRequestRidesOutAFailedLookup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"items":[]}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	_, port, _ := net.SplitHostPort(u.Host)
	fakeNames(t, found("127.0.0.1"), timedOut)
	c := Client{URL: "http://mealie.test:" + port, Token: "tok-123"}
	for i := range 2 {
		var out struct{ Items []any }
		if err := c.get(context.Background(), "/api/households/shopping/lists", nil, &out); err != nil {
			t.Fatalf("request %d: %v", i+1, err)
		}
	}
}

func TestFailKindTellsLookupsApart(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&net.DNSError{IsNotFound: true}, "name not found"},
		{&net.DNSError{IsTimeout: true}, "name lookup timed out"},
		{&net.DNSError{Err: "server misbehaving", IsTemporary: true}, "name lookup failed"},
		{&net.OpError{Op: "dial", Err: &net.DNSError{IsTimeout: true}}, "name lookup timed out"},
	} {
		if got := failKind(tc.err); got != tc.want {
			t.Errorf("failKind(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
