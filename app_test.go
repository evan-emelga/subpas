package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/evan-emelga/subpas/internal/align"
)

// The window can only read an error that is text, with a code for the message.
func TestErrorsReachTheWindow(t *testing.T) {
	for code, err := range map[string]error{
		"canceled": fmt.Errorf("match: %w", context.Canceled),
		"short":    align.ErrTooShort,
		"missing":  fs.ErrNotExist,
		"other":    errors.New(`a "strange" error`),
	} {
		text, ok := formatError(err).(string)
		if !ok {
			t.Fatalf("%s: the error is not text", code)
		}
		var p Problem
		if e := json.Unmarshal([]byte(text), &p); e != nil || p.Code != code || p.Detail != err.Error() {
			t.Errorf("%s: got %s", code, text)
		}
	}
}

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
