package model

import (
	"slices"
	"testing"
)

func TestExtractHashtags(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"no hashtags", "merhaba dünya", []string{}},
		{"basic and lowercase", "Merhaba #GoLang ve #Backend!", []string{"golang", "backend"}},
		{"deduplicate preserving order", "#Go #redis #GO #Redis #go", []string{"go", "redis"}},
		{"turkish unicode letters", "#Türkiye #Yazılım_2026 (#çekirdek)", []string{"türkiye", "yazılım_2026", "çekirdek"}},
		{"ignore url fragment and email", "see https://example.com#section or a#b", []string{}},
		{"bare hash ignored", "# #! #123", []string{"123"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractHashtags(tc.text)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("ExtractHashtags(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}
