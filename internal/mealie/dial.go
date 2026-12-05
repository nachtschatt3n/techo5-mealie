package mealie

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

// A device on a busy Wi-Fi channel can wait most of a second for each packet, and then a name lookup runs
// out of time now and then while the server itself answers fine. So the addresses a lookup found are kept,
// and when a later lookup fails without an answer (it timed out, or no server could be reached) the request
// goes to the addresses found last, rather than failing a refresh over a lookup that would have given the
// same answer. A name the server says does not exist is not covered: that is an answer, and the address on
// the setup page may well have been changed or removed.

// lookupWait is how long a lookup is given when there are addresses to fall back on: past it, the request
// goes to those rather than spending the request's whole time on a lookup that is not coming back.
const lookupWait = 4 * time.Second

// lookup finds a name's addresses. A variable so tests can stand in for the network.
var lookup = func(ctx context.Context, host string) ([]string, error) {
	return net.DefaultResolver.LookupHost(ctx, host)
}

// names holds the addresses each name was last found at.
type names struct {
	mu    sync.Mutex
	last  map[string][]string
	stale map[string]bool // a name now being reached at its last addresses, logged once when it starts and ends
}

var known = &names{last: map[string][]string{}, stale: map[string]bool{}}

// resolve finds host's addresses, or the ones it was last found at when the lookup gets no answer.
func (n *names) resolve(ctx context.Context, host string) ([]string, error) {
	if net.ParseIP(host) != nil {
		return []string{host}, nil
	}
	n.mu.Lock()
	prev := n.last[host]
	n.mu.Unlock()

	lctx := ctx
	if len(prev) > 0 {
		var cancel context.CancelFunc
		lctx, cancel = context.WithTimeout(ctx, lookupWait)
		defer cancel()
	}
	addrs, err := lookup(lctx, host)

	n.mu.Lock()
	defer n.mu.Unlock()
	if err == nil && len(addrs) > 0 {
		n.last[host] = addrs
		if n.stale[host] {
			delete(n.stale, host)
			slog.Info("mealie: the name is found again")
		}
		return addrs, nil
	}
	var dns *net.DNSError
	if len(prev) == 0 || ctx.Err() != nil || (errors.As(err, &dns) && dns.IsNotFound) {
		return nil, err
	}
	if !n.stale[host] {
		n.stale[host] = true
		// Neither the name nor the addresses go to the log, as with every other failure here.
		slog.Info("mealie: the name lookup got no answer, using the addresses it was last found at", "kind", FailKind(err))
	}
	return prev, nil
}

var dialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}

// dial connects to addr through known, trying each address in turn. The transport still checks the
// certificate against the name in the request, not against the address dialed.
func dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	addrs, err := known.resolve(ctx, host)
	if err != nil {
		return nil, &net.OpError{Op: "dial", Net: network, Err: err}
	}
	return dialEach(ctx, network, addrs, port, dialer.DialContext)
}

// dialFloor is the least time an address is given before the next is tried, unless less is left.
var dialFloor = 2 * time.Second

// dialEach tries each address in turn, each with its share of the time ctx has left (and at least
// dialFloor of it), as Go's own dialer does: an address that takes the packets and never answers (an
// IPv6 address with no route, say) does not use up a command's 3.5 s before the next is tried.
func dialEach(ctx context.Context, network string, addrs []string, port string, dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	var first error
	for i, a := range addrs {
		actx, cancel := ctx, context.CancelFunc(func() {})
		if dl, ok := ctx.Deadline(); ok && i < len(addrs)-1 {
			left := time.Until(dl)
			share := left / time.Duration(len(addrs)-i)
			if share < dialFloor {
				share = min(dialFloor, left)
			}
			actx, cancel = context.WithTimeout(ctx, share)
		}
		c, err := dial(actx, network, net.JoinHostPort(a, port))
		cancel()
		if err == nil {
			return c, nil
		}
		if first == nil {
			first = err
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, first
}

// transport is the default one, dialing through known.
func transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = dial
	return t
}
