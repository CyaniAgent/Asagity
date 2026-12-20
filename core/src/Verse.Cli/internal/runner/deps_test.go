package runner

import (
	"errors"
	"testing"
)

func TestParseDepsArgs(t *testing.T) {
	cases := []struct {
		args   []string
		action string
		target string
		ok     bool
	}{
		{nil, "install", "all", true},
		{[]string{"install"}, "install", "all", true},
		{[]string{"verify"}, "verify", "all", true},
		{[]string{"go"}, "install", "go", true},
		{[]string{"dotnet"}, "install", "dotnet", true},
		{[]string{"install", "go"}, "install", "go", true},
		{[]string{"go", "install"}, "install", "go", true},
		{[]string{"verify", "dotnet"}, "verify", "dotnet", true},
		{[]string{".net"}, "install", "dotnet", true},
		{[]string{"all"}, "install", "all", true},
		{[]string{"bogus"}, "", "", false},
		{[]string{"install", "bogus"}, "", "", false},
		{[]string{"install", "go", "extra"}, "", "", false},
	}
	for _, c := range cases {
		action, target, ok := ParseDepsArgs(c.args)
		if ok != c.ok || (ok && (action != c.action || target != c.target)) {
			t.Errorf("ParseDepsArgs(%v) = (%q,%q,%v), want (%q,%q,%v)",
				c.args, action, target, ok, c.action, c.target, c.ok)
		}
	}
}

func TestInstallDepsOrderAndFailFast(t *testing.T) {
	var order []string
	goFn := func() error { order = append(order, "go"); return nil }
	dotnetFn := func() error { order = append(order, "dotnet"); return nil }

	order = nil
	if err := installDeps(DepsAll, goFn, dotnetFn); err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != "go" || order[1] != "dotnet" {
		t.Errorf("all order = %v, want [go dotnet]", order)
	}

	order = nil
	failGo := func() error { order = append(order, "go"); return errors.New("boom") }
	if err := installDeps(DepsAll, failGo, dotnetFn); err == nil {
		t.Fatal("expected go failure")
	}
	if len(order) != 1 || order[0] != "go" {
		t.Errorf("fail-fast order = %v, want [go] only", order)
	}

	order = nil
	if err := installDeps(DepsDotNet, goFn, dotnetFn); err != nil {
		t.Fatal(err)
	}
	if len(order) != 1 || order[0] != "dotnet" {
		t.Errorf("dotnet-only order = %v", order)
	}
}
