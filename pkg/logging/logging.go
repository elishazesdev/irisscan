// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package logging builds slog handlers with a uniform shape: text/json
// format, level, optional source location and service/env attributes.
package logging

import (
	"io"
	"log/slog"
)

type Format string

const (
	FormatText Format = "text"
	FormatJSON Format = "json"
)

type Options struct {
	Level       slog.Level
	Format      Format
	AddSource   bool
	ServiceName string
	Env         string
}

func New(out io.Writer, o Options) *slog.Logger {
	if o.Format == "" {
		o.Format = FormatText
	}

	opts := &slog.HandlerOptions{
		Level:     o.Level,
		AddSource: o.AddSource,
	}

	var handler slog.Handler
	if o.Format == FormatJSON {
		handler = slog.NewJSONHandler(out, opts)
	} else {
		handler = slog.NewTextHandler(out, opts)
	}

	logger := slog.New(handler)
	if o.ServiceName != "" {
		logger = logger.With("service", o.ServiceName)
	}
	if o.Env != "" {
		logger = logger.With("env", o.Env)
	}

	return logger
}

func LogLevelByString(levelStr string) slog.Level {
	switch levelStr {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelDebug
	}
}
