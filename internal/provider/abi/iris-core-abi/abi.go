// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package irisabi holds the ABIs extracted from the iris-core Foundry build
// (../iris-core/out) with jq, plus abigen bindings for the contracts whose
// generated types do not collide inside this single package.
package irisabi

import "embed"

// ABIFiles exposes every extracted *.abi.json (Iris, Pod, Blm, WhitelistBlm,
// AaveV3Adapter, MorphoBlueAdapter, Bundler3, EthereumGeneralAdapter1) to the
// indexer, so the dry-run/engine loads them without touching the filesystem.
//
//go:embed *.abi.json
var ABIFiles embed.FS
