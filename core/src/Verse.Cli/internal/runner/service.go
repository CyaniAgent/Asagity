// Package runner service identifiers.
//
// Canonical short keys are used as CLI arguments, pid/log file stems and
// status-map keys. User-facing text always uses DisplayName, never the short
// key — see docs/core/versetool.md.
package runner

import "strings"

// Canonical short service identifiers.
const (
	Core    = "core"     // Core Engine (Go daemon, :2048)
	Service = "service"  // Service Modules (.NET API, :2050)
	DB      = "db"       // Database (PostgreSQL container)
	CacheDB = "cache-db" // Valkey (cache database container)
)

// AllServices is the pseudo-key that targets every service.
const AllServices = "all"

// All lists every manageable service in display order.
var All = []string{Core, Service, DB, CacheDB}

// legacyNames maps pre-rename tokens to canonical keys. Kept so saved scripts
// and session history keep working; new commands/docs use the canonical keys.
var legacyNames = map[string]string{
	"engine": Core,
	"api":    Service,
	"redis":  CacheDB,
	"valkey": CacheDB,
}

// Normalize resolves a user-supplied token to a canonical short key.
// The empty token and "all" both mean AllServices.
func Normalize(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == AllServices {
		return AllServices, true
	}
	if key, ok := legacyNames[s]; ok {
		return key, true
	}
	for _, key := range All {
		if s == key {
			return s, true
		}
	}
	return "", false
}

// DisplayName returns the full human-facing name of a service key.
func DisplayName(key string) string {
	switch key {
	case Core:
		return "Core Engine"
	case Service:
		return "Service Modules"
	case DB:
		return "Database"
	case CacheDB:
		return "Valkey"
	case AllServices:
		return "all services"
	}
	return key
}

// ComposeService maps a canonical key to its docker compose service name.
func ComposeService(key string) string {
	switch key {
	case DB:
		return "postgres"
	case CacheDB:
		return "valkey"
	}
	return key
}
