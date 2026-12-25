package validation

import "testing"

func TestEmail(t *testing.T) {
	for _, test := range []struct {
		value string
		valid bool
	}{
		{value: "customer@example.com", valid: true},
		{value: "", valid: false},
		{value: "not-an-email", valid: false},
		{value: "Customer <customer@example.com>", valid: false},
	} {
		t.Run(test.value, func(t *testing.T) {
			if got := Email(test.value); got != test.valid {
				t.Fatalf("Email(%q) = %t, want %t", test.value, got, test.valid)
			}
		})
	}
}
