package fakemealie

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/test/parity"
)

// The plan moved to another day keeps every entry's place around the fixtures' day, the week entry's
// end included, across a month and a DST change, from any zone.
func TestPlanOnMovesThePlan(t *testing.T) {
	f, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	before := dates(t, f)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	// 2027-03-28 is the day Berlin's clocks go forward; 23:30 there is still that day.
	f.PlanOn(time.Date(2027, 3, 28, 23, 30, 0, 0, berlin))
	after := dates(t, f)
	if len(after) != len(before) {
		t.Fatalf("%d entries, want %d", len(after), len(before))
	}
	days := int(time.Date(2027, 3, 28, 0, 0, 0, 0, time.UTC).Sub(civil(parity.Today)).Hours() / 24)
	for i := range before {
		for k, b := range before[i] {
			want := b.AddDate(0, 0, days)
			if got := after[i][k]; !got.Equal(want) {
				t.Errorf("entry %d %s: %s, want %s", i, k, got.Format(time.DateOnly), want.Format(time.DateOnly))
			}
		}
	}
	if !after[0]["date"].Equal(time.Date(2027, 3, 28, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the fixtures' first day is %s, want 2027-03-28", after[0]["date"].Format(time.DateOnly))
	}
}

// dates is each plan entry's date and endDate as the fake serves them, asked for a wide window.
func dates(t *testing.T, f *Fake) []map[string]time.Time {
	t.Helper()
	srv := f.Start()
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/households/mealplans?start_date=2000-01-01&end_date=2100-01-01&include_week_entries=true", nil)
	req.Header.Set("Authorization", "Bearer "+Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(b, &page); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	var out []map[string]time.Time
	for _, e := range page.Items {
		m := map[string]time.Time{}
		for _, k := range []string{"date", "endDate"} {
			if s, ok := e[k].(string); ok {
				d, err := time.Parse(time.DateOnly, s)
				if err != nil {
					t.Fatal(err)
				}
				m[k] = d
			}
		}
		out = append(out, m)
	}
	return out
}
