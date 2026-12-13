// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package contractabi embeds the auxiliary contract ABIs shared by the
// provider components (Multicall3 etc.), stored next to iris-core-abi.
package contractabi

import _ "embed"

// Multicall3ABI is the canonical Multicall3 aggregate3 ABI (Call3/Return
// structs; the signature and selector 0x82ad56cb are checked by the test
// internal/provider/multicall.TestAggregate3Selector).
//
//go:embed multicall3.abi.json
var Multicall3ABI []byte
