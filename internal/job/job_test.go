package job

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/evan-emelga/subpas/internal/media"
	"github.com/evan-emelga/subpas/internal/subtitle"
)

// clip.mkv is 7 minutes of His Girl Friday (1940, public domain), from 10:00.
const clipStart, clipEnd = 600.0, 1020.0

func needFFmpeg(t *testing.T) {
	t.Helper()
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("%s is missing in CI", name)
			}
			t.Skipf("%s is not in PATH", name)
		}
	}
}

// writeSubtitle makes an SRT for the clip, with a time error.
func writeSubtitle(t *testing.T, path string, damage func(float64) float64) (truth []float64) {
	t.Helper()
	f, err := os.Open("../align/testdata/friday.en.times")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var b strings.Builder
	stamp := func(s float64) string {
		ms := int(math.Round(s * 1000))
		return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
	}
	for sc := bufio.NewScanner(f); sc.Scan(); {
		var from, to float64
		if _, err := fmt.Sscan(sc.Text(), &from, &to); err != nil {
			t.Fatal(err)
		}
		from, to = from/1000-clipStart, to/1000-clipStart
		if from < 1 || to > clipEnd-clipStart {
			continue
		}
		truth = append(truth, from)
		fmt.Fprintf(&b, "%d\n%s --> %s\nBaris yang ke-%d, dan ini tidak penting\n\n", len(truth), stamp(damage(from)), stamp(damage(to)), len(truth))
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return truth
}

func wantStarts(t *testing.T, path string, truth []float64) {
	t.Helper()
	got, err := subtitle.Load(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Cues) != len(truth) {
		t.Fatalf("got %d lines, want %d", len(got.Cues), len(truth))
	}
	for i, c := range got.Cues {
		if d := c.Start.Seconds() - truth[i]; math.Abs(d) > 0.4 {
			t.Fatalf("line %d is off by %.2f s", i+1, d)
		}
	}
}

func quiet(Stage, float64) {}

func TestFullProcess(t *testing.T) {
	needFFmpeg(t)
	ctx := context.Background()
	// Spaces, brackets and other letters are common in movie names.
	dir := filepath.Join(t.TempDir(), "Film Keluarga é")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	clip, err := os.ReadFile("testdata/clip.mkv")
	if err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "His Girl Friday (1940) [1080p].mkv")
	if err := os.WriteFile(video, clip, 0o644); err != nil {
		t.Fatal(err)
	}
	sidecar := filepath.Join(dir, "His Girl Friday (1940) [1080p].srt")

	// 1. The subtitle already has the name of the video, but is 12.5 s late.
	truth := writeSubtitle(t, sidecar, func(s float64) float64 { return s + 12.5 })
	m, err := Run(ctx, video, sidecar, quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("audio: %+v, checks %+v", m.Parts, m.Checks)
	if m.Method != FromAudio || !m.Sure || m.Language != "ind" {
		t.Fatalf("method %s, sure %v, language %s", m.Method, m.Sure, m.Language)
	}
	saved, err := m.Save(0)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Path != sidecar || saved.Backup != sidecar+".bak" {
		t.Fatalf("%+v", saved)
	}
	wantStarts(t, sidecar, truth)

	// 2. A second save with a small shift must not make another backup.
	saved, err = m.Save(200 * time.Millisecond)
	if err != nil || saved.Backup != "" {
		t.Fatalf("%+v %v", saved, err)
	}
	later := make([]float64, len(truth))
	for i := range truth {
		later[i] = truth[i] + 0.2
	}
	wantStarts(t, sidecar, later)

	// 3. The combined MKV has the subtitle inside, and the same video size.
	combined, err := m.Combine(ctx, 0, func(float64) {})
	if err != nil {
		t.Fatal(err)
	}
	info, err := media.Probe(ctx, combined)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Subs) != 1 || info.Subs[0].Language != "ind" || !info.Subs[0].Default || len(info.Audio) != 1 {
		t.Fatalf("%+v", info)
	}

	// 4. Now the video has a subtitle track, so it is the reference. The new
	// subtitle has PAL speed.
	pal := filepath.Join(dir, "download.srt")
	truth = writeSubtitle(t, pal, func(s float64) float64 { return s/(25/(24000.0/1001)) + 3 })
	m, err = Run(ctx, combined, pal, quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("track: ratio %.4f, %+v, checks %+v", m.Ratio, m.Parts, m.Checks)
	if m.Method != FromTrack || !m.Sure || len(m.Checks) < 4 {
		t.Fatalf("method %s, sure %v, %d checks", m.Method, m.Sure, len(m.Checks))
	}
	if saved, err = m.Save(0); err != nil {
		t.Fatal(err)
	}
	wantStarts(t, saved.Path, truth)

	left, err := filepath.Glob(filepath.Join(dir, "*.part"))
	if err != nil || len(left) > 0 {
		t.Errorf("temporary files stay behind: %v %v", left, err)
	}
}

func TestCancelStopsTheWork(t *testing.T) {
	needFFmpeg(t)
	sub := filepath.Join(t.TempDir(), "a.srt")
	writeSubtitle(t, sub, func(s float64) float64 { return s })
	ctx, cancel := context.WithCancel(context.Background())
	_, err := Run(ctx, "testdata/clip.mkv", sub, func(s Stage, _ float64) {
		if s == Listening {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestBackupKeepsEveryOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.srt")
	for i, want := range []string{path + ".bak", path + ".bak2"} {
		got, err := backup(path, []byte{byte(i)})
		if err != nil || got != want {
			t.Fatalf("got %s %v, want %s", got, err, want)
		}
	}
	if b, _ := os.ReadFile(path + ".bak"); len(b) != 1 || b[0] != 0 {
		t.Fatal("the first backup changed")
	}
}
