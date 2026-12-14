package main

import (
	"testing"
	"time"
)

func TestCommandPair(t *testing.T) {
	type step struct {
		ms                  int
		down, other, cancel bool
	}
	tests := []struct {
		name  string
		steps []step
		want  int
	}{
		{"two taps", []step{{0, true, false, false}, {50, false, false, false}, {140, true, false, false}, {190, false, false, false}}, 1},
		{"second press within gap", []step{{0, true, false, false}, {50, false, false, false}, {300, true, false, false}, {500, false, false, false}}, 1},
		{"second press outside gap", []step{{0, true, false, false}, {50, false, false, false}, {400, true, false, false}, {420, false, false, false}}, 0},
		{"single", []step{{0, true, false, false}, {50, false, false, false}}, 0},
		{"held", []step{{0, true, false, false}, {300, false, false, false}, {350, true, false, false}, {390, false, false, false}}, 0},
		{"slow", []step{{0, true, false, false}, {50, false, false, false}, {600, true, false, false}, {650, false, false, false}}, 0},
		{"shortcut", []step{{0, true, false, false}, {30, true, false, true}, {50, false, false, false}, {120, true, false, false}, {160, false, false, false}}, 0},
		{"other modifier", []step{{0, true, true, false}, {50, false, false, false}, {120, true, false, false}, {160, false, false, false}}, 0},
		{"mouse between", []step{{0, true, false, false}, {50, false, false, false}, {80, false, false, true}, {120, true, false, false}, {160, false, false, false}}, 0},
		{"triple fires once", []step{{0, true, false, false}, {50, false, false, false}, {100, true, false, false}, {150, false, false, false}, {200, true, false, false}, {250, false, false, false}}, 1},
		{"recover after chord", []step{{0, true, false, false}, {20, true, false, true}, {50, false, false, false}, {100, true, false, false}, {150, false, false, false}, {200, true, false, false}, {250, false, false, false}}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var d commandPair
			got := 0
			start := time.Unix(100, 0)
			for _, s := range tc.steps {
				if s.cancel {
					d.cancel()
				} else if d.update(s.down, s.other, start.Add(time.Duration(s.ms)*time.Millisecond)) {
					got++
				}
			}
			if got != tc.want {
				t.Fatalf("fired %d times, want %d", got, tc.want)
			}
		})
	}
}
