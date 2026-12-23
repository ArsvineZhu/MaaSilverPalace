package vision

import (
	"path/filepath"
	"testing"
)

func TestAvatarMatcher_LoadsLiveTemplatesAndDiscriminates(t *testing.T) {
	dir := filepath.Clean(filepath.Join("..", "..", "assets", "resource", "base", "image", "avatars"))
	m, err := LoadAvatarMatcher(dir)
	if err != nil {
		t.Fatalf("LoadAvatarMatcher(%s) failed: %v", dir, err)
	}
	if m.Count() < 17 {
		t.Fatalf("expected >=17 live avatar templates, got %d", m.Count())
	}
	cases := [][2]string{
		{"ashley", "default.png"},
		{"ashley", "skin_new_assistant.png"},
		{"ashley", "skin_magical_night.png"},
		{"gratia", "default.png"},
		{"cynthia_ii", "default.png"},
		{"tinsley", "default.png"},
	}
	for _, tc := range cases {
		img, lErr := loadPNGAsRGBA(filepath.Join(dir, tc[0], tc[1]))
		if lErr != nil {
			t.Fatalf("load %v: %v", tc, lErr)
		}
		got := m.MatchCircle(img, 32, 32, 32)
		if !got.Hit || got.CharID != tc[0] || got.Score < 0.95 {
			t.Fatalf("self-match %s failed: %+v", tc[0], got)
		}
	}
}
