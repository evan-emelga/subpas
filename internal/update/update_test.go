package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.1.0", "1.0.1", true}, {"1.10.0", "1.9.9", true}, {"2.0.0", "1.9.9", true},
		{"1.1.0", "1.1.0", false}, {"1.0.9", "1.1.0", false}, {"", "1.1.0", false}, {"1.2", "1.1.0", false}, {"1.2.0-beta", "1.1.0", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// serve gives one release with version 1.2.0. sums is the list of checksums, and
// the default is a correct one.
func serve(t *testing.T, content, sums string) (Source, *int) {
	t.Helper()
	downloads, name := 0, "SubPas-1.2.0-"+fileType
	if sums == "" {
		sums = fmt.Sprintf("%064d  SubPas-1.2.0-other.zip\n%x  %s\n", 0, sha256.Sum256([]byte(content)), name)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/SHA256SUMS.txt", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, sums) })
	mux.HandleFunc("/download/v1.2.0/"+name, func(w http.ResponseWriter, _ *http.Request) {
		downloads++
		fmt.Fprint(w, content)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return Source{Releases: s.URL, Agent: "test"}, &downloads
}

func TestDownload(t *testing.T) {
	ctx, dir := context.Background(), filepath.Join(t.TempDir(), "update")
	s, downloads := serve(t, "new app", "")
	latest, err := s.Latest(ctx, "1.1.0")
	if err != nil || latest == nil || latest.Version != "1.2.0" {
		t.Fatalf("got %v, %v", latest, err)
	}
	_ = os.MkdirAll(dir, 0o700)
	for _, old := range []string{"SubPas-1.1.0-old.exe", "download-123", "tries-1.1.0"} {
		_ = os.WriteFile(filepath.Join(dir, old), nil, 0o600)
	}
	for range 2 {
		u, err := s.Download(ctx, latest, dir)
		if err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(u.path); string(data) != "new app" {
			t.Errorf("got %q", data)
		}
	}
	if *downloads != 1 {
		t.Errorf("%d downloads, want 1", *downloads)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("old files stay: %v", files)
	}
	// A file that changed on the disk must not run.
	u, _ := s.Download(ctx, latest, dir)
	_ = os.WriteFile(u.path, []byte("bad app"), 0o600)
	if err := u.Apply(t.TempDir(), false); !errors.Is(err, errDigest) {
		t.Errorf("got %v", err)
	}
	if latest.Failed(dir) {
		t.Error("one try is not enough to stop")
	}
	_ = u.Apply(t.TempDir(), false)
	if !latest.Failed(dir) {
		t.Error("two tries must stop the automatic update")
	}
}

func TestNoUpdate(t *testing.T) {
	ctx, sum := context.Background(), fmt.Sprintf("%064d", 1)
	for name, c := range map[string]struct{ sums, current string }{
		"same version":        {"", "1.2.0"},
		"older release":       {"", "1.3.0"},
		"no file for this OS": {sum + "  SubPas-1.2.0-other.zip\n", "1.1.0"},
		"no checksum":         {"abc  SubPas-1.2.0-" + fileType + "\n", "1.1.0"},
		"a path in the name":  {sum + "  SubPas-1.2.0-/../../" + fileType + "\n", "1.1.0"},
		"a web page":          {"<html>Sign in to this network</html>", "1.1.0"},
	} {
		s, _ := serve(t, "a", c.sums)
		if got, err := s.Latest(ctx, c.current); got != nil || err != nil {
			t.Errorf("%s: got %v, %v", name, got, err)
		}
	}
	s, _ := serve(t, "a", sum+"  SubPas-1.2.0-"+fileType+"\r\n")
	latest, err := s.Latest(ctx, "1.1.0")
	if err != nil || latest == nil {
		t.Fatalf("got %v, %v", latest, err)
	}
	dir := t.TempDir()
	if _, err := s.Download(ctx, latest, dir); !errors.Is(err, errDigest) {
		t.Errorf("a damaged download: got %v", err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("a damaged download stays: %v", files)
	}
}

// SUBPAS_LIVE=1 go test -run Live -v ./internal/update asks GitHub.
func TestLive(t *testing.T) {
	if os.Getenv("SUBPAS_LIVE") == "" {
		t.Skip("set SUBPAS_LIVE=1 to use the internet")
	}
	s := Source{Releases: "https://github.com/evan-emelga/subpas/releases", Agent: "SubPas/test"}
	latest, err := s.Latest(context.Background(), "1.0.0")
	if err != nil || latest == nil {
		t.Fatalf("got %v, %v", latest, err)
	}
	u, err := s.Download(context.Background(), latest, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s %s %s", u.Version, u.Page, u.path)
}
