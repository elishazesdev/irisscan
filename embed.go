// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

package irisscan

import "embed"

//go:embed views static migrations
var FS embed.FS

//go:embed config.example.yaml
var ExampleConfig []byte

//go:embed migrations/*.up.sql
var MigrationFiles embed.FS
