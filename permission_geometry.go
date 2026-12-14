package main

import "github.com/egoist/mygo"

const (
	permissionGuideWidth  = 420
	permissionGuideHeight = 112
	permissionGuideGap    = 10
)

// permissionGuideBounds keeps the helper immediately below the system window
// whenever that fits. On a short display, keep it visible along the same
// display's bottom edge rather than moving another application's window.
func permissionGuideBounds(system, work mygo.Rectangle, found bool) mygo.Rectangle {
	const margin = 8
	width := min(permissionGuideWidth, max(1, work.Width-2*margin))
	height := min(permissionGuideHeight, max(1, work.Height-2*margin))
	x := work.X + (work.Width-width)/2
	y := work.Y + work.Height - height - margin
	if found {
		x = system.X + (system.Width-width)/2
		y = system.Y + system.Height + permissionGuideGap
	}
	left, top := work.X+margin, work.Y+margin
	right, bottom := work.X+work.Width-width-margin, work.Y+work.Height-height
	// A helper that exactly fits below the system window may reach the work
	// area edge. Keep the optional margin only for the fallback placement.
	x = min(max(x, left), max(left, right))
	y = min(max(y, top), max(top, bottom))
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}
