// Package mode defines the Asagity server runtime modes.
//
// Three modes are supported:
//
//	lite         - developer debugging, SQLite + in-process memory cache.
//	dev          - developer debugging against real PostgreSQL + Valkey with
//	               disposable, optimized container settings.
//	production   - regular deployment, PostgreSQL + Valkey (default).
//
// The mode is resolved from the --mode flag first, then the ASAGITY_MODE
// environment variable, and falls back to production when unset or invalid.
package mode

import (
	"flag"
	"os"
	"strings"
)

// Mode is a server runtime mode.
type Mode string

const (
	// Lite runs with SQLite and an in-process memory cache; zero external processes.
	Lite Mode = "lite"
	// Dev runs PostgreSQL + Valkey with disposable optimized settings (see the
	// *-dev-db compose files); stricter production checks do not apply.
	Dev Mode = "dev"
	// Production runs with PostgreSQL and Valkey.
	Production Mode = "production"
)

// EnvKey is the environment variable that selects the runtime mode.
const EnvKey = "ASAGITY_MODE"

// FlagName is the CLI flag that overrides the environment variable.
const FlagName = "mode"

// Default is used when no mode is configured or the value is invalid.
const Default = Production

// Parse normalizes s into a Mode. It reports false for unknown values.
func Parse(s string) (Mode, bool) {
	switch Mode(strings.ToLower(strings.TrimSpace(s))) {
	case Dev:
		return Dev, true
	case Lite:
		return Lite, true
	case Production:
		return Production, true
	default:
		return Default, false
	}
}

// FromEnv resolves the mode from the environment, defaulting to production.
func FromEnv() Mode {
	if m, ok := Parse(os.Getenv(EnvKey)); ok {
		return m
	}
	return Default
}

// Resolve prefers flagValue over raw (usually config-loaded env), then the
// environment, and finally the default. Empty and invalid values fall through.
func Resolve(flagValue, raw string) Mode {
	if m, ok := Parse(flagValue); ok {
		return m
	}
	if m, ok := Parse(raw); ok {
		return m
	}
	return FromEnv()
}

// RegisterFlag registers the --mode flag on fs and returns its pointer.
func RegisterFlag(fs *flag.FlagSet) *string {
	return fs.String(FlagName, "", "runtime mode: lite|dev|production (overrides "+EnvKey+")")
}

// RequiresDatabase reports whether the mode needs any database at all. All
// supported modes do; the former databaseless mock mode was removed.
func (m Mode) RequiresDatabase() bool {
	return true
}

// NeedsExternalServices reports whether the mode needs PostgreSQL/Valkey processes.
func (m Mode) NeedsExternalServices() bool {
	return m == Production || m == Dev
}

// String returns the wire value of the mode.
func (m Mode) String() string {
	return string(m)
}
