// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package buildinfo carries the build stamp of the binary: version, git sha
// and build time.
//
// The product is published as screenshots, so a picture without a stamp is not
// admissible evidence: every page footer and GET /v1/status print the same
// three values, and a reviewer can attribute (or reject) any capture.
//
// Values are injected with -ldflags (see Makefile). Anything not injected is
// recovered from debug.ReadBuildInfo (Go records vcs.revision/vcs.time for
// builds outside -trimpath-less module mode); anything still unknown is
// reported as the literal "unknown" — never as an empty string, so a missing
// stamp is visible instead of silently blank.
package buildinfo

import (
	"runtime/debug"
	"sync"
)

// Injected from the command line:
//
//	go build -ldflags "-X irisscan/internal/buildinfo.Version=v1.2.3
//	  -X irisscan/internal/buildinfo.GitSHA=abc1234
//	  -X irisscan/internal/buildinfo.BuiltAt=2026-12-08T11:35:00Z"
var (
	Version = ""
	GitSHA  = ""
	BuiltAt = ""
)

var (
	once sync.Once
	ver  string
	sha  string
	at   string
)

// Stamp resolves the three build-stamp fields exactly once.
func Stamp() (version, gitSHA, builtAt string) {
	once.Do(func() {
		ver, sha, at = Version, GitSHA, BuiltAt
		if ver == "" {
			ver = "dev"
		}
		if sha == "" || at == "" {
			if info, ok := debug.ReadBuildInfo(); ok {
				if sha == "" || at == "" {
					for _, s := range info.Settings {
						if sha == "" && s.Key == "vcs.revision" && len(s.Value) >= 7 {
							sha = s.Value[:7]
						}
						if at == "" && s.Key == "vcs.time" {
							at = s.Value
						}
					}
				}
				if ver == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
					ver = info.Main.Version
				}
			}
		}
		if ver == "" {
			ver = "unknown"
		}
		if sha == "" {
			sha = "unknown"
		}
		if at == "" {
			at = "unknown"
		}
	})
	return ver, sha, at
}

// Line is the single rendering used by the page footer and the JSON status:
//
//	dev · d04a412 · built 2026-12-08T11:35:00Z
func Line() string {
	ver, sha, at := Stamp()
	return ver + " · " + sha + " · built " + at
}
