// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package defi composes the protocol-specific charts of accounts of the
// vault into one chart that can be fed to the ledger engine.
package defi

import (
	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

// VaultChart returns the combined chart of accounts used by the IRIS.
// Charts never overlap; ledger.Chart.Validate catches any future collision.
func VaultChart() ledger.Chart {
	parts := []ledger.Chart{iris.Chart()}

	total := 0
	for _, p := range parts {
		total += len(p)
	}

	chart := make(ledger.Chart, 0, total)
	for _, p := range parts {
		chart = append(chart, p...)
	}
	return chart
}

// NewVault builds a ledger engine with the combined vault chart.
func NewVault() (*ledger.Engine, error) {
	return ledger.New(VaultChart())
}
