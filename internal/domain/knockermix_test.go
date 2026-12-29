package domain

import "testing"

func TestHasKnockermixTag(t *testing.T) {
	tests := []struct {
		content string
		want    bool
	}{
		{"#knockermix https://soundcloud.com/a/b", true},
		{"https://soundcloud.com/a/b #KnockerMix", true},
		{"new one!\n#knockermix", true},
		{"(#knockermix)", true},
		{"#knockermixes from last night", true},
		{"knockermix https://soundcloud.com/a/b", false},
		{"#knockermixtape", false},
		{"https://example.com/#knockermix", false},
		{"https://example.com/mix#knockermix", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := HasKnockermixTag(tt.content); got != tt.want {
			t.Errorf("HasKnockermixTag(%q) = %v, want %v", tt.content, got, tt.want)
		}
	}
}
