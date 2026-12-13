package defi

import (
	"testing"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

// TestVaultChartIsTheIrisChart pins the composition point of this package: with
// a single protocol VaultChart must be exactly iris.Chart(), and it must pass
// the ledger's own validation — that is what NewVault relies on. The package
// has no production importer yet, so these tests are what keeps it honest
// (the alternative was deleting it; covering it was chosen instead).
func TestVaultChartIsTheIrisChart(t *testing.T) {
	got, want := VaultChart(), iris.Chart()

	if len(got) != len(want) {
		t.Fatalf("VaultChart has %d accounts, iris.Chart has %d", len(got), len(want))
	}
	for i := range got {
		if got[i].Code != want[i].Code ||
			got[i].Type != want[i].Type ||
			got[i].AllowNegative != want[i].AllowNegative {
			t.Errorf("account %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if _, err := ledger.New(got); err != nil {
		t.Errorf("VaultChart does not validate: %v", err)
	}
}

// TestNewVaultBuildsAWorkingEngine: NewVault must hand back an engine whose
// chart loaded and whose empty ledger already satisfies the accounting
// equation.
func TestNewVaultBuildsAWorkingEngine(t *testing.T) {
	e, err := NewVault()
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	if e == nil {
		t.Fatal("NewVault returned a nil engine")
	}
	if err := e.VerifyAccountingEquation(); err != nil {
		t.Errorf("a fresh vault ledger must satisfy the accounting equation: %v", err)
	}
}
