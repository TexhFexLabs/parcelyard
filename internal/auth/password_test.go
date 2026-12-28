package auth

import (
	"context"
	"strings"
	"testing"
)

// TestNobodyCostsTheSame: the stand-in for a missing account has to use the same work as a real hash.
func TestNobodyCostsTheSame(t *testing.T) {
	h, err := HashAdmin(context.Background(), "ein langes Testpasswort")
	if err != nil {
		t.Fatal(err)
	}
	a, b := strings.Split(h, "$"), strings.Split(Nobody, "$")
	if len(a) != len(b) || a[1] != b[1] || a[2] != b[2] || a[3] != b[3] || len(a[4]) != len(b[4]) || len(a[5]) != len(b[5]) {
		t.Fatalf("%s\n%s", h, Nobody)
	}
	if good, err := CheckPassword(context.Background(), Nobody, ""); good || err != nil {
		t.Fatal(good, err)
	}
}
