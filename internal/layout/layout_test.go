package layout

import "testing"

func TestOf(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want Class
		desc int
	}{{960, 480, Short, 2}, {1280, 800, Tall, 6}, {800, 1280, Portrait, 3}, {1024, 600, Tall, 6}, {1280, 600, Short, 2}, {0, 0, Tall, 6}} {
		l := Of(c.w, c.h)
		if l.Class != c.want || l.DescLines != c.desc {
			t.Errorf("Of(%d, %d) = %s, %d lines", c.w, c.h, l.Class, l.DescLines)
		}
	}
	if l := Of(1280, 800); l.PhotoW != 493 || l.PhotoH != 277 {
		t.Errorf("Show 8 photo %dx%d", l.PhotoW, l.PhotoH)
	}
	if l := Of(800, 1280); l.PhotoW <= 640 {
		t.Error("an upright panel's photo is not wider than 640, so it would not get the original")
	}
}
