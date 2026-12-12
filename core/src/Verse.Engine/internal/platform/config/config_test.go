package config

import "testing"

func TestIsWeakSecret(t *testing.T) {
	tests := []struct {
		name   string
		secret string
		weak   bool
	}{
		{"empty", "", true},
		{"dev default", "asagity_secret_miku_39", true},
		{"placeholder", "REPLACE_ME_WITH_A_RANDOM_32_BYTE_SECRET", true},
		{"lowercase placeholder", "replace_me_with_a_random_secret", true},
		{"strong secret", "a-strong-production-jwt-secret-32b", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isWeakSecret(tt.secret); got != tt.weak {
				t.Errorf("isWeakSecret(%q) = %v, want %v", tt.secret, got, tt.weak)
			}
		})
	}
}
