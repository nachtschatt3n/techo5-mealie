// Package parity holds the Mealie fixtures the add-on is compared with the native Meals page on: the
// lists, the plan of 2026-11-23 and the recipes of the native page's preview tests (meals_previews_test.go,
// meals_plan_test.go mealsPlanEntries, meals_cook_test.go cookRecipe), as Mealie's API would send them.
package parity

import (
	"bytes"
	"embed"
	"image"
	"image/color"
	"image/png"
	"time"
)

// FS is the fixtures: lists.json, list-<id>.json, mealplans.json, recipe-<slug>.json, recipes.json, favorites.json, about.json.
//
//go:embed fixtures/*.json
var FS embed.FS

// Today is the made-up day of the fixtures: a Monday, in the middle of the morning.
var Today = time.Date(2026, 11, 23, 9, 30, 0, 0, time.UTC)

// Read is one fixture's bytes.
func Read(name string) ([]byte, error) { return FS.ReadFile("fixtures/" + name) }

// Picture is the native fixtures' made-up thumbnail: a 120 by 90 gradient PNG (meals_plan_test.go
// mealsPlanPNG).
func Picture() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 120, 90))
	for y := range 90 {
		for x := range 120 {
			img.SetRGBA(x, y, color.RGBA{uint8(2 * x), uint8(2 * y), 90, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
