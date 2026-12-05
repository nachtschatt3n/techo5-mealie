package text

import (
	"testing"
	"time"
)

func TestGermanHasEveryKey(t *testing.T) {
	for _, k := range Keys() {
		if !Has("de", k) {
			t.Errorf("German lacks %s", k)
		}
	}
}

func TestFormats(t *testing.T) {
	for _, c := range []struct {
		s    int
		lang string
		want string
	}{{0, "en", ""}, {20, "en", "1 min"}, {2700, "en", "45 min"}, {3600, "en", "1 h"}, {4500, "en", "1 h 15 min"}, {4500, "de", "1 Std. 15 Min."}} {
		if got := Duration(c.s, c.lang); got != c.want {
			t.Errorf("Duration(%d, %s) = %q", c.s, c.lang, got)
		}
	}
	d := time.Date(2026, 11, 25, 9, 30, 0, 0, time.UTC)
	if Clock(d, true) != "9:30 AM" || Clock(d, false) != "09:30" || ShortWeekday(d, "de") != "Mi" ||
		MonthDay(d, "de") != "25. November" || Weekday(d, "en") != "Wednesday" || MonthDay(d, "en") != "November 25" {
		t.Error("dates")
	}
	late := time.Date(2026, 12, 2, 0, 42, 0, 0, time.UTC)
	if Clock(late, false) != "00:42" || Clock(late, true) != "12:42 AM" {
		t.Error("Clock past midnight")
	}
	if Lang("de-AT") != "de" || Lang("fr") != "en" || Num(1.5) != "1.5" || Num(4) != "4" {
		t.Error("Lang or Num")
	}
	if T("de", "meals_to_buy", 5) != "5 zu kaufen" || T("en", "nope") != "nope" {
		t.Error("T")
	}
}

// The welcome names the screen's language only ("en", "de"), not the device's 12/24-hour choice: auto
// is 24-hour unless the tag names a 12-hour region, and the clock setting decides over it.
func TestHour12(t *testing.T) {
	for _, c := range []struct {
		setting, tag string
		want         bool
	}{
		{"", "en", false}, {"auto", "en", false}, {"", "de", false}, {"", "", false}, {"", "en-GB", false},
		{"", "en-US", true}, {"auto", "en_us", true}, {"24h", "en-US", false}, {"12h", "de", true},
		{" 12H ", "en", true}, {"bogus", "en", false},
	} {
		if got := Hour12(c.setting, c.tag); got != c.want {
			t.Errorf("Hour12(%q, %q) = %v, want %v", c.setting, c.tag, got, c.want)
		}
	}
}
