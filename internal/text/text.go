// Package text is the add-on's words in English and German. The meals_* keys are copied from techo5's
// echod/internal/lib/locale/text.go at 54788b4d (meals-up-7-blueprint-v4); the few keys the add-on adds
// (addon_*) are marked. Dates and clock times follow lib/locale for the two languages.
package text

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

var en = map[string]string{
	"meals":                 "Meals",
	"meals_shopping":        "Shopping",
	"meals_plan":            "Plan",
	"meals_cooking":         "Cooking",
	"meals_loading":         "Loading…",
	"meals_unreachable":     "Mealie isn't reachable",
	"meals_token_refused":   "Mealie refused the token. Check it on the setup page.",
	"meals_use_https":       "Use the https address on the setup page.",
	"meals_offline_as_of":   "Offline, as of %s",
	"meals_retry":           "Retry",
	"meals_updated":         "updated %s",
	"meals_shopping_list":   "Shopping list",
	"meals_to_buy":          "%d to buy",
	"meals_done_count":      "Done (%d)",
	"meals_nothing_to_buy":  "Nothing to buy",
	"meals_save_failed":     "Couldn't save, try again",
	"meals_undo":            "Undo",
	"meals_this_week":       "This week",
	"meals_today":           "Today",
	"meals_tomorrow":        "Tomorrow",
	"meals_breakfast":       "Breakfast",
	"meals_lunch":           "Lunch",
	"meals_dinner":          "Dinner",
	"meals_side":            "Side",
	"meals_snack":           "Snack",
	"meals_drink":           "Drink",
	"meals_dessert":         "Dessert",
	"meals_nothing_planned": "Nothing planned",
	"meals_nothing_week":    "Nothing planned for the next 7 days",
	"meals_minutes":         "%d min",
	"meals_hours":           "%d h",
	"meals_hours_minutes":   "%d h %d min",
	"meals_ingredients":     "Ingredients",
	"meals_ingredients_n":   "Ingredients (%d)",
	"meals_servings":        "%s servings",
	"meals_serving":         "%s serving",
	"meals_step_of":         "Step %d of %d",
	"meals_start":           "Start",
	"meals_next":            "Next",
	"meals_back":            "Back",
	"meals_finish":          "Finish",
	"meals_recipe_gone":     "This recipe is no longer in Mealie",
	"meals_not_scaled":      "Some amounts aren't scaled",

	// Added by the add-on.
	"addon_not_set_up":  "Set up Mealie on the setup page",
	"addon_tonight":     "Tonight: %s",
	"addon_show_more":   "Show more",
	"addon_show_first":  "Back to the top",
	"addon_more_n":      "+%d more",
	"addon_no_recipes":  "No recipes in Mealie",
	"addon_none_found":  "No recipe found",
	"addon_close":       "Close",
	"addon_space":       "Space",
	"addon_type":        "Type a recipe's name",
	"addon_search":      "Search",
	"addon_favorites":   "Favorites",
	"addon_all_recipes": "All",
	"addon_recipes":     "Recipes",
}

var de = map[string]string{
	"meals":                 "Essen",
	"meals_shopping":        "Einkauf",
	"meals_plan":            "Plan",
	"meals_cooking":         "Kochen",
	"meals_loading":         "Lädt…",
	"meals_unreachable":     "Mealie ist nicht erreichbar",
	"meals_token_refused":   "Mealie hat das Token abgelehnt. Prüfe es auf der Einrichtungsseite.",
	"meals_use_https":       "Auf der Einrichtungsseite die https-Adresse verwenden.",
	"meals_offline_as_of":   "Offline, Stand %s",
	"meals_retry":           "Nochmal",
	"meals_updated":         "Stand %s",
	"meals_shopping_list":   "Einkaufsliste",
	"meals_to_buy":          "%d zu kaufen",
	"meals_done_count":      "Erledigt (%d)",
	"meals_nothing_to_buy":  "Nichts zu kaufen",
	"meals_save_failed":     "Speichern fehlgeschlagen, nochmal versuchen",
	"meals_undo":            "Rückgängig",
	"meals_this_week":       "Diese Woche",
	"meals_today":           "Heute",
	"meals_tomorrow":        "Morgen",
	"meals_breakfast":       "Frühstück",
	"meals_lunch":           "Mittagessen",
	"meals_dinner":          "Abendessen",
	"meals_side":            "Beilage",
	"meals_snack":           "Snack",
	"meals_drink":           "Getränk",
	"meals_dessert":         "Dessert",
	"meals_nothing_planned": "Nichts geplant",
	"meals_nothing_week":    "Nichts geplant für die nächsten 7 Tage",
	"meals_minutes":         "%d Min.",
	"meals_hours":           "%d Std.",
	"meals_hours_minutes":   "%d Std. %d Min.",
	"meals_ingredients":     "Zutaten",
	"meals_ingredients_n":   "Zutaten (%d)",
	"meals_servings":        "%s Portionen",
	"meals_serving":         "%s Portion",
	"meals_step_of":         "Schritt %d von %d",
	"meals_start":           "Start",
	"meals_next":            "Weiter",
	"meals_back":            "Zurück",
	"meals_finish":          "Fertig",
	"meals_recipe_gone":     "Dieses Rezept ist nicht mehr in Mealie",
	"meals_not_scaled":      "Manche Mengen werden nicht umgerechnet",

	"addon_not_set_up":  "Mealie auf der Einrichtungsseite einrichten",
	"addon_tonight":     "Heute Abend: %s",
	"addon_show_more":   "Mehr zeigen",
	"addon_show_first":  "Zurück zum Anfang",
	"addon_more_n":      "+%d weitere",
	"addon_no_recipes":  "Keine Rezepte in Mealie",
	"addon_none_found":  "Kein Rezept gefunden",
	"addon_close":       "Schließen",
	"addon_space":       "Leer",
	"addon_type":        "Rezeptnamen tippen",
	"addon_search":      "Suchen",
	"addon_favorites":   "Favoriten",
	"addon_all_recipes": "Alle",
	"addon_recipes":     "Rezepte",
}

// Lang is the language the add-on speaks for a BCP 47 tag from hello: "de" for German, else "en".
func Lang(tag string) string {
	t := strings.ToLower(strings.TrimSpace(tag))
	if t == "de" || strings.HasPrefix(t, "de-") || strings.HasPrefix(t, "de_") {
		return "de"
	}
	return "en"
}

// T is the words of key in lang, formatted with args when there are any. A key German lacks is English.
func T(lang, key string, args ...any) string {
	s, ok := "", false
	if lang == "de" {
		s, ok = de[key]
	}
	if !ok {
		s, ok = en[key]
	}
	if !ok {
		s = key
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Keys is every key English has, for a test that German has them all.
func Keys() []string {
	out := make([]string, 0, len(en))
	for k := range en {
		out = append(out, k)
	}
	return out
}

// Has is whether lang has its own words for key.
func Has(lang, key string) bool {
	if lang == "de" {
		_, ok := de[key]
		return ok
	}
	_, ok := en[key]
	return ok
}

var (
	deDays      = [7]string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}
	deShortDays = [7]string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}
	deMonths    = [12]string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
)

// Weekday is the day's name: "Monday", "Montag".
func Weekday(t time.Time, lang string) string {
	if lang == "de" {
		return deDays[t.Weekday()]
	}
	return t.Format("Monday")
}

// ShortWeekday is "Mon", "Mo".
func ShortWeekday(t time.Time, lang string) string {
	if lang == "de" {
		return deShortDays[t.Weekday()]
	}
	return t.Format("Mon")
}

// MonthDay is "November 23", "23. November".
func MonthDay(t time.Time, lang string) string {
	if lang == "de" {
		return strconv.Itoa(t.Day()) + ". " + deMonths[t.Month()-1]
	}
	return t.Format("January 2")
}

// Clock is a time of day as the page says it: "00:42" on a 24-hour clock, "12:42 AM" on a 12-hour one
// (display clockText: "15:04" or "3:04 PM").
func Clock(t time.Time, hour12 bool) string {
	if hour12 {
		return t.Format("3:04 PM")
	}
	return t.Format("15:04")
}

// Hour12 is whether times are said on a 12-hour clock, from the clock setting ("24h", "12h", or
// "auto"/"" for the device's language). The device's own 12/24-hour choice (config Screen.Clock24) is
// not in an add-on's welcome, which gives only the screen's language, and that is "en" or "de" without a
// region: so auto is 24-hour except for a tag that names a region where the 12-hour clock is the usual
// one (en-US and the like). An English screen is often on a 24-hour clock, and
// clock: 12h is there for one that is not.
func Hour12(setting, tag string) bool {
	switch strings.ToLower(strings.TrimSpace(setting)) {
	case "24h":
		return false
	case "12h":
		return true
	}
	t := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"))
	switch t {
	case "en-us", "en-ca", "en-au", "en-nz", "en-in", "en-ph":
		return true
	}
	return false
}

// Duration is how long a recipe takes, in words, or "" when it does not say: rounded to whole minutes,
// at least one, "45 min", "1 h", "1 h 15 min" (lib/display mealsPlanTime).
func Duration(seconds int, lang string) string {
	if seconds <= 0 {
		return ""
	}
	m := (seconds + 30) / 60
	switch {
	case m < 1:
		m = 1
		fallthrough
	case m < 60:
		return T(lang, "meals_minutes", m)
	case m%60 == 0:
		return T(lang, "meals_hours", m/60)
	}
	return T(lang, "meals_hours_minutes", m/60, m%60)
}

// MealType is the word for an entry's meal type, "" for one there is no word for.
func MealType(t, lang string) string {
	switch t {
	case "breakfast", "lunch", "dinner", "side", "snack", "drink", "dessert":
		return T(lang, "meals_"+t)
	}
	return ""
}

// Num is a number with one decimal, ".0" dropped (cookNum): "4", "1.5".
func Num(f float64) string {
	s := strconv.FormatFloat(f, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0")
}
