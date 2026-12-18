package service

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestTrayMenuAtIcon(t *testing.T) {
	icon := mygo.Rectangle{X: 1800, Y: 1040, Width: 24, Height: 24}
	for _, c := range []struct {
		name string
		icon mygo.Rectangle
		at   mygo.Point
		want bool
	}{
		{"on the taskbar icon", icon, mygo.Point{X: 1810, Y: 1050}, true},
		{"just beside it", icon, mygo.Point{X: 1830, Y: 1050}, true},
		// A status bar of another app at the top of the screen mirrors the
		// icon; Windows still reports the taskbar's spot.
		{"a status bar at the top", icon, mygo.Point{X: 1810, Y: 12}, false},
		{"icon not shown", mygo.Rectangle{}, mygo.Point{X: 0, Y: 0}, false},
	} {
		if got := menuAtIcon(c.icon, c.at); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
