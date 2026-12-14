package main

import "testing"

func TestMacNativeBindings(t *testing.T) {
	if err := loadMac(); err != nil {
		t.Fatal(err)
	}
	t.Logf("accessibility=%t, post events=%t", mac.trusted(), mac.postAllowed())
}

func TestMacPasteEnabledAttributeDistinguishesUnsupportedFromDisabled(t *testing.T) {
	if err := loadMac(); err != nil {
		t.Fatal(err)
	}
	copyAttr, getTypeID, boolTypeID, boolValue, release := mac.copyAttr, mac.getTypeID, mac.boolTypeID, mac.boolValue, mac.release
	defer func() {
		mac.copyAttr, mac.getTypeID, mac.boolTypeID, mac.boolValue, mac.release = copyAttr, getTypeID, boolTypeID, boolValue, release
	}()
	for _, tc := range []struct {
		name                     string
		code                     int32
		value                    uintptr
		validType, enabled, want bool
	}{
		{name: "TextEdit omits optional enabled attribute", code: -25205, want: true},
		{name: "explicitly enabled", value: 42, validType: true, enabled: true, want: true},
		{name: "explicitly disabled", value: 42, validType: true},
		{name: "unresponsive provider", code: -25204},
		{name: "invalid element", code: -25202},
		{name: "provider failure", code: -25200},
		{name: "missing value despite success"},
		{name: "wrong attribute type", value: 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			releases := 0
			mac.copyAttr = func(element, attribute uintptr, out *uintptr) int32 {
				if element != 1 || attribute != mac.attrs["AXEnabled"] {
					t.Fatal("queried unexpected element or attribute")
				}
				*out = tc.value
				return tc.code
			}
			mac.getTypeID = func(uintptr) uintptr {
				if tc.validType {
					return 7
				}
				return 8
			}
			mac.boolTypeID = func() uintptr { return 7 }
			mac.boolValue = func(uintptr) bool { return tc.enabled }
			mac.release = func(value uintptr) {
				if value != tc.value {
					t.Fatal("released unrelated AX object")
				}
				releases++
			}
			if got := macEnabledForPaste(1); got != tc.want {
				t.Fatalf("enabled gate=%t, want %t", got, tc.want)
			}
			if tc.value != 0 && tc.code == 0 && releases != 1 {
				t.Fatalf("attribute value released %d times", releases)
			}
		})
	}
}
