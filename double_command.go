package main

import "time"

// A pair contains only two short Command presses and releases. Other
// modifiers, ordinary key presses and mouse clicks break the sequence.
type commandPair struct {
	down     bool
	dirty    bool
	pressed  time.Time
	released time.Time
}

func (d *commandPair) cancel() { d.dirty = true; d.released = time.Time{} }
func (d *commandPair) update(down, other bool, now time.Time) bool {
	if other {
		d.cancel()
	}
	if down == d.down {
		return false
	}
	d.down = down
	if down {
		d.pressed = now
		d.dirty = other
		return false
	}
	pressed := d.pressed
	valid := !d.dirty && !other && !pressed.IsZero() && now.Sub(pressed) <= 250*time.Millisecond
	d.pressed = time.Time{}
	d.dirty = false
	if !valid {
		d.released = time.Time{}
		return false
	}
	// The user's second press must begin within the double-tap gap. Measuring
	// until its release incorrectly rejects an otherwise valid short press.
	if !d.released.IsZero() && pressed.Sub(d.released) <= 300*time.Millisecond {
		d.released = time.Time{}
		return true
	}
	d.released = now
	return false
}
