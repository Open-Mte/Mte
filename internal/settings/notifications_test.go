package settings

import (
	"slices"
	"testing"
)

func TestNotificationStatePersistence(t *testing.T) {
	dir := t.TempDir()
	base := Store{Dir: dir}

	// Missing file returns zero state without error.
	got, err := base.LoadNotificationState()
	if err != nil {
		t.Fatalf("load missing state: %v", err)
	}
	if got.DoNotDisturb || len(got.SilencedSources) != 0 {
		t.Fatalf("unexpected default state: %+v", got)
	}

	// Saving through a profile store still writes to application-level Base().Dir.
	profileStore := base.ForProfile("work")
	err = profileStore.SaveNotificationState(NotificationState{
		DoNotDisturb:    true,
		SilencedSources: []string{"LSP", "Git", "LSP", " "},
	})
	if err != nil {
		t.Fatalf("save state: %v", err)
	}

	loaded, err := base.LoadNotificationState()
	if err != nil {
		t.Fatalf("load saved state: %v", err)
	}
	if !loaded.DoNotDisturb {
		t.Fatal("expected DoNotDisturb=true")
	}
	if want := []string{"Git", "LSP"}; !slices.Equal(loaded.SilencedSources, want) {
		t.Fatalf("SilencedSources = %v, want %v", loaded.SilencedSources, want)
	}
	if m := loaded.SilencedMap(); !m["Git"] || !m["LSP"] || len(m) != 2 {
		t.Fatalf("unexpected SilencedMap: %v", m)
	}
}
