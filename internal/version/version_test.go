package version

import (
	"strings"
	"testing"
)

func TestCurrentNotEmpty(t *testing.T) {
	if Current() == "" || Current() == "dev" {
		t.Fatalf("Current() = %q, expected a concrete version", Current())
	}
}

func TestCurrentSemverShape(t *testing.T) {
	// Expected form: MAJOR.MINOR.PATCH, digits only.
	v := Current()
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		t.Fatalf("Current() = %q, expected MAJOR.MINOR.PATCH", v)
	}
	for _, p := range parts {
		if p == "" {
			t.Fatalf("Current() = %q, empty component", v)
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				t.Fatalf("Current() = %q, component %q is not numeric", v, p)
			}
		}
	}
}
