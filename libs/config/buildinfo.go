// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"fmt"
	"log/slog"
	"strings"
)

const (
	// DefaultBuildVersion is the fallback semantic version used before Makefile
	// -ldflags injection (matching root Makefile's "0.0.0-dev" fallback).
	DefaultBuildVersion = "0.0.0-dev"

	// DefaultBuildUnknown is the fallback Commit and BuildDate value used when
	// -ldflags metadata is absent.
	DefaultBuildUnknown = "unknown"
)

// Build metadata variables aligned with root Makefile -ldflags (ADR-0008).
//
// When root Makefile builds a service with
// VERSION_LIBS=github.com/ladrost/princesspink/libs/config, these variables are
// populated automatically at link time and read via [CurrentBuildInfo].
// Services using the default VERSION_LIBS=main declare equivalent package main
// variables and pass them to [NewBuildInfo].
var (
	// Version is the semantic service version injected from services/<svc>/VERSION.
	Version = DefaultBuildVersion

	// Commit is the short Git commit SHA injected by root Makefile -ldflags.
	Commit = DefaultBuildUnknown

	// BuildDate is the UTC RFC 3339 build timestamp injected by root Makefile -ldflags.
	BuildDate = DefaultBuildUnknown
)

// BuildInfo carries standardized link-time version metadata propagated across
// libs/logging, libs/telemetry, /healthz probes, and gRPC service_version
// fields (ADR-0006, ADR-0008).
type BuildInfo struct {
	// Version is the semantic service version from services/<service>/VERSION.
	Version string `json:"version"`

	// Commit is the short Git commit SHA of the build.
	Commit string `json:"commit"`

	// BuildDate is the UTC RFC 3339 timestamp of the build.
	BuildDate string `json:"build_date"`
}

// NewBuildInfo constructs a normalized [BuildInfo], substituting
// [DefaultBuildVersion] and [DefaultBuildUnknown] for blank inputs.
func NewBuildInfo(version, commit, buildDate string) BuildInfo {
	v := strings.TrimSpace(version)
	if v == "" {
		v = DefaultBuildVersion
	}
	c := strings.TrimSpace(commit)
	if c == "" {
		c = DefaultBuildUnknown
	}
	d := strings.TrimSpace(buildDate)
	if d == "" {
		d = DefaultBuildUnknown
	}
	return BuildInfo{
		Version:   v,
		Commit:    c,
		BuildDate: d,
	}
}

// CurrentBuildInfo returns a [BuildInfo] populated from this package's
// link-time [Version], [Commit], and [BuildDate] variables.
func CurrentBuildInfo() BuildInfo {
	return NewBuildInfo(Version, Commit, BuildDate)
}

// String formats b as a compact human-readable build identifier.
func (b BuildInfo) String() string {
	norm := NewBuildInfo(b.Version, b.Commit, b.BuildDate)
	return fmt.Sprintf("%s (commit=%s, built=%s)", norm.Version, norm.Commit, norm.BuildDate)
}

// LogValue implements [slog.LogValuer], emitting standard PrincessPink service
// metadata keys aligned with ADR-0003.
func (b BuildInfo) LogValue() slog.Value {
	norm := NewBuildInfo(b.Version, b.Commit, b.BuildDate)
	return slog.GroupValue(
		slog.String("service_version", norm.Version),
		slog.String("git_commit", norm.Commit),
		slog.String("build_date", norm.BuildDate),
	)
}
