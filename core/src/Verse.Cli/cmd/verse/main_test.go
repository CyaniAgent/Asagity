package main

import (
	"testing"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/mode"
)

func TestResolveStart(t *testing.T) {
	cases := []struct {
		name string
		args []string
		flag string
		svc  string
		md   mode.Mode
	}{
		{"bare start is production", nil, "", "all", mode.Production},
		{"start prod", []string{"prod"}, "", "all", mode.Production},
		{"start dev", []string{"dev"}, "", "all", mode.Dev},
		{"start lite", []string{"lite"}, "", "all", mode.Lite},
		{"start dev service", []string{"dev", "service"}, "", "service", mode.Dev},
		{"start core keeps production", []string{"core"}, "", "core", mode.Production},
		{"start dev api (legacy)", []string{"dev", "api"}, "", "api", mode.Dev},
		{"start engine (legacy)", []string{"engine"}, "", "engine", mode.Production},
		{"flag wins over alias", []string{"lite"}, "dev", "all", mode.Dev},
		{"flag alone", nil, "dev", "all", mode.Dev},
		{"bad flag falls back to alias", []string{"dev"}, "bogus", "all", mode.Dev},
	}
	for _, c := range cases {
		svc, md := resolveStart(c.args, c.flag)
		if svc != c.svc || md != c.md {
			t.Errorf("%s: got (%q,%v); want (%q,%v)", c.name, svc, md, c.svc, c.md)
		}
	}
}
