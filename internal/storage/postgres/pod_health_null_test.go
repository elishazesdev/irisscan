package postgres

import (
	"strings"
	"testing"
)

func TestAllNonResolvedExcludesResolved(t *testing.T) {
	if strings.Contains(allNonResolvedSQL, "'resolved'") {
		t.Errorf("AllNonResolved selects resolved pods: %s", allNonResolvedSQL)
	}
	for _, s := range []string{"'active'", "'overdue'", "'liquidatable'"} {
		if !strings.Contains(allNonResolvedSQL, s) {
			t.Errorf("AllNonResolved misses %s: %s", s, allNonResolvedSQL)
		}
	}
	if !strings.Contains(allNonResolvedSQL, "chain_id = $1") {
		t.Errorf("AllNonResolved is not scoped by chain: %s", allNonResolvedSQL)
	}
}

func TestNumOrZeroOrNull(t *testing.T) {
	if got := numOrZeroOrNull(""); got != nil {
		t.Errorf(`numOrZeroOrNull("") = %v, want nil (NULL)`, got)
	}
	if got := numOrZeroOrNull("0"); got != "0" {
		t.Errorf(`numOrZeroOrNull("0") = %v, want "0" (an explicit zero is data)`, got)
	}
	if got := numOrZeroOrNull("123"); got != "123" {
		t.Errorf(`numOrZeroOrNull("123") = %v, want "123"`, got)
	}
}
