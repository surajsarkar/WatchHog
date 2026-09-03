package models

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDataDir_PrefersWatchhog(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	hog := filepath.Join(tmp, ".watchhog")
	if err := os.MkdirAll(hog, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hog, "config.json"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}

	dir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != hog {
		t.Fatalf("got %s, want %s", dir, hog)
	}
}

func TestDataDir_FallsBackToLegacy(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	legacy := filepath.Join(tmp, ".watchtower")
	if err := os.MkdirAll(legacy, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}

	dir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != legacy {
		t.Fatalf("got %s, want %s", dir, legacy)
	}
}

func TestDataDir_DefaultsToWatchhog(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	dir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(tmp, ".watchhog")
	if dir != want {
		t.Fatalf("got %s, want %s", dir, want)
	}
}
