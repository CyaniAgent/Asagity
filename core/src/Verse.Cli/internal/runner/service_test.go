package runner

import "testing"

func TestNormalize(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"core", Core, true},
		{"service", Service, true},
		{"db", DB, true},
		{"cache-db", CacheDB, true},
		{"all", AllServices, true},
		{"", AllServices, true},
		{" CORE ", Core, true},
		{"engine", Core, true},   // legacy alias
		{"api", Service, true},   // legacy alias
		{"redis", CacheDB, true}, // legacy alias
		{"bogus", "", false},
	}
	for _, c := range cases {
		got, ok := Normalize(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("Normalize(%q) = (%q, %v), want (%q, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestDisplayName(t *testing.T) {
	cases := map[string]string{
		Core:        "Core Engine",
		Service:     "Service Modules",
		DB:          "Database",
		CacheDB:     "Valkey",
		AllServices: "all services",
		"web":       "web",
	}
	for key, want := range cases {
		if got := DisplayName(key); got != want {
			t.Errorf("DisplayName(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestComposeService(t *testing.T) {
	if got := ComposeService(DB); got != "postgres" {
		t.Errorf("ComposeService(db) = %q", got)
	}
	if got := ComposeService(CacheDB); got != "valkey" {
		t.Errorf("ComposeService(cache-db) = %q", got)
	}
}
