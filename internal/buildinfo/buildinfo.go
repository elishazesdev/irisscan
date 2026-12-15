// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

package buildinfo

import (
	"runtime/debug"
	"sync"
)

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

// Line renders the three fields as one line:
//
//	dev · d04a412 · built 2026-12-08T11:35:00Z
func Line() string {
	ver, sha, at := Stamp()
	return ver + " · " + sha + " · built " + at
}
