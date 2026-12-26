package database

import (
	"strings"
	"testing"
)

func TestIsValidComposePrefix(t *testing.T) {
	tests := []struct {
		name   string
		prefix string
		valid  bool
	}{
		{"default name", "asagity", true},
		{"single char", "a", true},
		{"digits and separators", "my-app_1", true},
		{"uppercase letters", "Asagity2", true},
		{"max length 63", strings.Repeat("a", 63), true},

		{"empty", "", false},
		{"too long 64", strings.Repeat("a", 64), false},
		{"leading dash", "-evil", false},
		{"leading underscore", "_evil", false},
		{"space and shell metachars", "a; rm -rf /", false},
		{"flag-like value", "--profile", false},
		{"slash", "a/b", false},
		{"dot", "a.b", false},
		{"non-ascii", "évil", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isValidComposePrefix(tt.prefix); got != tt.valid {
				t.Errorf("isValidComposePrefix(%q) = %v, want %v", tt.prefix, got, tt.valid)
			}
		})
	}
}

func TestComposeProjectName(t *testing.T) {
	tests := []struct {
		name string
		env  string
		want string
	}{
		{"unset falls back to default", "", "asagity"},
		{"valid prefix is kept", "custom_1", "custom_1"},
		{"flag-like prefix is rejected", "-evil", "asagity"},
		{"shell metachars are rejected", "a;id", "asagity"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ASAGITY_COMPOSE_PREFIX", tt.env)
			if got := composeProjectName(); got != tt.want {
				t.Errorf("composeProjectName() = %q, want %q", got, tt.want)
			}
		})
	}
}
