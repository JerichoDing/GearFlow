package main

import "testing"

func TestPermissionWindowMetadataBindings(t *testing.T) {
	if !loadPermissionGeometry() {
		t.Fatal("cannot load public window metadata APIs")
	}
	// Read only: neither launches System Settings nor requests any permission.
	if bounds, found := platformPermissionWindow(); found && (bounds.Width <= 100 || bounds.Height <= 100) {
		t.Fatalf("expected a regular System Settings window, got %+v", bounds)
	}
}
