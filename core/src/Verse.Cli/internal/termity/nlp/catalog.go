// Package nlp parses natural-language command lines for the Termity Base CLI.
//
// It is intentionally standard-library only. The tri-lingual phrase catalogs
// are embedded JSON so translators can edit data without touching Go code.
package nlp

import (
	"embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:embed catalog.en.json catalog.zh.json catalog.ja.json
var catalogFS embed.FS

// Catalog is one language's phrase data.
type Catalog struct {
	Messages  map[string]string              `json:"messages"`
	Verbs     map[string][]string            `json:"verbs"`
	Slots     map[string]map[string][]string `json:"slots"`
	Ambiguous map[string][]string            `json:"ambiguous"`
	Stopwords []string                       `json:"stopwords"`
}

var (
	catalogCache sync.Map // Lang -> *Catalog
)

func catalogFile(lang Lang) string {
	switch lang {
	case Zh:
		return "catalog.zh.json"
	case Ja:
		return "catalog.ja.json"
	default:
		return "catalog.en.json"
	}
}

func loadCatalog(lang Lang) *Catalog {
	if cached, ok := catalogCache.Load(lang); ok {
		return cached.(*Catalog)
	}
	data, err := catalogFS.ReadFile(catalogFile(lang))
	if err != nil {
		panic(fmt.Sprintf("nlp: embedded catalog %s: %v", catalogFile(lang), err))
	}
	var c Catalog
	if err := json.Unmarshal(data, &c); err != nil {
		panic(fmt.Sprintf("nlp: parse catalog %s: %v", catalogFile(lang), err))
	}
	catalogCache.Store(lang, &c)
	return &c
}

// CatalogFor exposes a parsed catalog (used by tests and the catalog checker).
func CatalogFor(lang Lang) *Catalog { return loadCatalog(lang) }

// T translates a message key, falling back to English and then to the key.
func T(key string, lang Lang) string {
	if c := loadCatalog(lang); c != nil {
		if v, ok := c.Messages[key]; ok && v != "" {
			return v
		}
	}
	if lang != En {
		if v, ok := loadCatalog(En).Messages[key]; ok && v != "" {
			return v
		}
	}
	return key
}

// Tf translates and formats a message key with fmt.Sprintf semantics.
func Tf(key string, lang Lang, args ...any) string {
	return fmt.Sprintf(T(key, lang), args...)
}

// CanonicalVerbs mirrors the verbs in internal/termity's registry. Keep the
// two lists in sync; S2 will add a compile-time cross-check in the termity
// package (nlp must not import termity to avoid an import cycle).
var CanonicalVerbs = []string{
	"start", "stop", "restart", "destroy", "status", "health", "doctor",
	"logs", "dev", "app", "db", "mode", "lang", "deps", "recent", "help", "exit",
}

func unique(list []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, s := range list {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// verbAliases merges all three languages into one verb -> aliases map.
func verbAliases() map[string][]string {
	out := map[string][]string{}
	for _, lang := range []Lang{En, Zh, Ja} {
		for verb, aliases := range loadCatalog(lang).Verbs {
			out[verb] = append(out[verb], aliases...)
		}
	}
	for verb := range out {
		out[verb] = unique(out[verb])
	}
	return out
}

// slotAliases merges all three languages for one slot kind and canonical key.
func slotAliases(kind, key string) []string {
	var out []string
	for _, lang := range []Lang{En, Zh, Ja} {
		out = append(out, loadCatalog(lang).Slots[kind][key]...)
	}
	return unique(out)
}

// slotKeys lists canonical keys in a stable order for a slot kind.
func slotKeys(kind string) []string {
	switch kind {
	case "service":
		return []string{"core", "service", "db", "cache-db", "all"}
	case "mode":
		return []string{"prod", "dev", "lite"}
	case "flag":
		return []string{"follow", "off"}
	case "action":
		return []string{"list", "enable", "disable", "build", "cache-clean", "install", "verify", "start", "stop", "setenv"}
	case "target":
		return []string{"core", "service", "web", "all"}
	case "deptarget":
		return []string{"go", "dotnet", "all"}
	case "lang":
		return []string{"auto", "zh", "en", "ja"}
	case "provider":
		return []string{"docker", "podman", "package", "panel", "apple", "manual", "auto"}
	}
	return nil
}

func stopwords() []string {
	var out []string
	for _, lang := range []Lang{En, Zh, Ja} {
		out = append(out, loadCatalog(lang).Stopwords...)
	}
	return unique(out)
}

func ambiguousHints() map[string][]string {
	out := map[string][]string{}
	for _, lang := range []Lang{En, Zh, Ja} {
		for hint, candidates := range loadCatalog(lang).Ambiguous {
			out[hint] = candidates
		}
	}
	return out
}
