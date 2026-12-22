package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A script with video data inside must not reach the system player.
func TestOnlyVideoTypesAreAccepted(t *testing.T) {
	clip, err := os.ReadFile("internal/job/testdata/clip.mkv")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"movie.bat", "movie.mkv.exe", "movie"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, clip, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := inspect(context.Background(), path); !errors.Is(err, errNotVideo) {
			t.Errorf("inspect %s: got %v", name, err)
		}
		if _, err := (&App{}).Match(path, "a.srt"); !errors.Is(err, errNotVideo) {
			t.Errorf("match %s: got %v", name, err)
		}
	}
	if !isVideo("Movie.MKV") {
		t.Error("the check must ignore upper case")
	}
}
