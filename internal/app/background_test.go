package app

import (
	"net/http"
	"testing"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/fakemealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
)

// day is what one day of the add-on with the page never opened asks of Mealie: the requests, and the
// local times of the ticks they were made in.
type day struct {
	n   int
	at  []time.Time
	loc *time.Location
}

// aDay runs the add-on for one local day from midnight in zone (23, 24 or 25 hours), ticking every 30 s
// with the page not in view, on the settings given (the address, the token and the zone are added), and
// counts the requests to Mealie.
func aDay(t *testing.T, zone string, date time.Time, settings map[string]any) day {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, rigOpt{settings: map[string]any{"address": "", "token": ""}})
	start := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	r.clk.T = start
	s := map[string]any{"address": r.srv.URL, "token": fakemealie.Token, "time_zone": zone}
	for k, v := range settings {
		s[k] = v
	}
	d := day{loc: loc}
	count := func() {
		if n := len(r.fake.Log()); n > d.n {
			for range n - d.n {
				d.at = append(d.at, r.clk.Now().In(loc))
			}
			d.n = n
		}
	}
	r.event(api.EventSettings, api.Values{Values: s})
	r.drain()
	count()
	// The last tick is the one before the next midnight, which belongs to the next day.
	for r.clk.Now().Add(30 * time.Second).Before(end) {
		r.clk.Add(30 * time.Second)
		r.a.Tick()
		r.drain()
		count()
	}
	return d
}

// hoursOf is the local hours d's requests were made in, counted.
func (d day) hoursOf() map[int]int {
	out := map[int]int{}
	for _, at := range d.at {
		out[at.Hour()]++
	}
	return out
}

// With the card on and the page never opened, Mealie is read only during the card's hours: at once when
// they open, then the plan and the list every 5 minutes. Three requests a round (the lists, the list,
// the plan): 120 rounds in the default 10 hours, 360 requests a day. 1.0.0 read around the clock: 288
// rounds, 864 requests (576 reads of the plan or the list), as the card set to all day still does.
func TestBackgroundOnlyInTheCardsHours(t *testing.T) {
	for _, tc := range []struct {
		name, zone  string
		date        time.Time
		settings    map[string]any
		want        int
		first, last string // the local times of the first and the last request
		hours       func(h int) bool
	}{
		{name: "card 12 to 22", zone: "Europe/Berlin", date: date(2026, 11, 24), settings: map[string]any{"card": true},
			want: 360, first: "12:00", last: "21:55", hours: func(h int) bool { return h >= 12 && h < 22 }},
		{name: "card off", zone: "Europe/Berlin", date: date(2026, 11, 24), settings: map[string]any{"card": false}, want: 0},
		{name: "card 20 to 2", zone: "Europe/Berlin", date: date(2026, 11, 24),
			settings: map[string]any{"card": true, "card_from": 20.0, "card_until": 2.0},
			want:     216, first: "00:00", last: "23:55", hours: func(h int) bool { return h >= 20 || h < 2 }},
		{name: "card all day", zone: "Europe/Berlin", date: date(2026, 11, 24),
			settings: map[string]any{"card": true, "card_from": 0.0, "card_until": 24.0},
			want:     864, first: "00:00", last: "23:55", hours: func(int) bool { return true }},
		// The days the clocks change: 23 and 25 hours long, the card's hours still 10 on the wall clock.
		{name: "Berlin, spring forward", zone: "Europe/Berlin", date: date(2027, 3, 28), settings: map[string]any{"card": true},
			want: 360, first: "12:00", last: "21:55", hours: func(h int) bool { return h >= 12 && h < 22 }},
		{name: "Berlin, fall back", zone: "Europe/Berlin", date: date(2027, 10, 31), settings: map[string]any{"card": true},
			want: 360, first: "12:00", last: "21:55", hours: func(h int) bool { return h >= 12 && h < 22 }},
		{name: "Chicago, spring forward", zone: "America/Chicago", date: date(2027, 3, 14), settings: map[string]any{"card": true},
			want: 360, first: "12:00", last: "21:55", hours: func(h int) bool { return h >= 12 && h < 22 }},
		// Over midnight on the night the hour from 2 to 3 comes twice: 1 to 3 is three hours of the wall
		// clock that night (1, the first 2, the second 2), 36 rounds.
		{name: "Berlin, fall back, 1 to 3", zone: "Europe/Berlin", date: date(2027, 10, 31),
			settings: map[string]any{"card": true, "card_from": 1.0, "card_until": 3.0},
			want:     108, first: "01:00", last: "02:55", hours: func(h int) bool { return h >= 1 && h < 3 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := aDay(t, tc.zone, tc.date, tc.settings)
			t.Logf("%d requests, by local hour %v", d.n, d.hoursOf())
			if d.n != tc.want {
				t.Errorf("%d requests in the day, want %d", d.n, tc.want)
			}
			if d.n == 0 {
				return
			}
			if got := d.at[0].Format("15:04:05"); got != tc.first+":00" {
				t.Errorf("first request at %s, want %s (at once when the hours open)", got, tc.first)
			}
			if got := d.at[len(d.at)-1].Format("15:04"); got != tc.last {
				t.Errorf("last request at %s, want %s", got, tc.last)
			}
			for _, at := range d.at {
				if !tc.hours(at.Hour()) {
					t.Errorf("a request at %s, outside the card's hours", at.Format("15:04 MST"))
				}
			}
		})
	}
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// Outside the card's hours the page still reads what it shows, as 1.0.0 did: the list every 30 s while
// Shopping is in view, the plan when Plan is; nothing once the page is put away.
func TestForegroundOutsideTheCardsHours(t *testing.T) {
	// parity.Today is 09:30 UTC, before the default hours.
	r := newRig(t, rigOpt{settings: map[string]any{"address": "", "token": ""}})
	r.event(api.EventSettings, api.Values{Values: map[string]any{"address": r.srv.URL, "token": fakemealie.Token,
		"card": true, "time_zone": "UTC"}})
	r.drain()
	if n := len(r.fake.Log()); n != 0 {
		t.Fatalf("%d requests at 09:30 with the page away", n)
	}
	lists := func() int { return r.fake.Count(http.MethodGet, "/api/households/shopping/lists") }
	plans := func() int { return r.fake.Count(http.MethodGet, "/api/households/mealplans") }
	r.shown(true)
	if lists() == 0 {
		t.Fatal("the list not read when the page came into view")
	}
	before := lists()
	for range 4 { // two minutes on Shopping
		r.clk.Add(30 * time.Second)
		r.a.Tick()
		r.drain()
	}
	// Each read is two requests: the lists, then the list.
	if got := (lists() - before) / 2; got != 4 {
		t.Errorf("%d reads of the list in 2 minutes on Shopping, want 4", got)
	}
	r.a.Model().SetView(model.Plan)
	r.a.Tick()
	r.drain()
	if plans() != 1 {
		t.Errorf("%d reads of the plan on Plan, want 1", plans())
	}
	r.shown(false)
	n := len(r.fake.Log())
	for range 60 { // half an hour away, before noon
		r.clk.Add(30 * time.Second)
		r.a.Tick()
		r.drain()
	}
	if got := len(r.fake.Log()) - n; got != 0 {
		t.Errorf("%d requests with the page away outside the card's hours", got)
	}
}
