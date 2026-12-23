package find

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for name, want := range map[string]string{
		"Oppenheimer.2023.2160p.UHD.BluRay.REMUX.HDR10.HEVC-GHD.mkv":     "Oppenheimer 2023",
		"Blade.Runner.2049.2017.2160p.BluRay.x265-TERMiNAL.mkv":          "Blade Runner 2049 2017",
		"1917.2019.1080p.BluRay.mkv":                                     "1917 2019",
		"1917.1080p.BluRay.mkv":                                          "1917",
		"2001 A Space Odyssey (1968) [2160p] [4K] [BluRay] [YTS.MX].mp4": "2001 A Space Odyssey 1968",
		"Mission Impossible - The Final Reckoning (2025).mkv":            "Mission Impossible The Final Reckoning 2025",
		"www.example.org - Dune.Part.Two.2024.REPACK.WEBRip.x264.mp4":    "Dune Part Two 2024",
		"[Group]Sinners.2025.WEB-DL.mkv":                                 "Sinners 2025",
		"[REC].2007.1080p.BluRay.mkv":                                    "REC 2007",
		"Satans.Slaves.AKA.Pengabdi.Setan.2017.1080p.mkv":                "Satans Slaves 2017",
		"Spider-Man.No.Way.Home.2021.EXTENDED.2160p.mkv":                 "Spider-Man No Way Home 2021",
		"Ocean's Eleven 1080p BrRip x264.mp4":                            "Ocean's Eleven",
		"Amélie.2001.mkv":                                                "Amélie 2001",
		"The Matrix.mkv":                                                 "The Matrix",
	} {
		if got := Parse(name).String(); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

func TestGuessUsesTheFolderOnlyForTheSameMovie(t *testing.T) {
	for path, want := range map[string]string{
		"/films/Dune Part Two (2024) 2160p/00800.m2ts":       "Dune Part Two 2024",
		"/films/Dune Part Two (2024) 2160p/dune.part.2.mkv":  "Dune Part Two 2024",
		"/films/Film 2024/Oppenheimer.1080p.mkv":             "Oppenheimer",
		"/films/Film 2024/Oppenheimer.2023.1080p.BluRay.mkv": "Oppenheimer 2023",
		"/Downloads/movie.mkv":                               "Downloads", // the user can correct it
	} {
		if got := Guess(filepath.FromSlash(path)).String(); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
}

// fake answers like the two services.
func fake(t *testing.T, answers map[string]string) *Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "SubPas/test" {
			t.Errorf("the app name is missing: %q", r.UserAgent())
		}
		body, ok := answers[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return &Client{Movies: s.URL, Subtitles: s.URL, Files: "example.org", Agent: "SubPas/test", HTTP: s.Client()}
}

func TestSearchPutsTheRightYearFirst(t *testing.T) {
	c := fake(t, map[string]string{
		"/catalog/movie/top/search=Dune.json": `{"metas":[
			{"id":"tt1160419","name":"Dune","releaseInfo":"2021"},
			{"id":"tt0087182","name":"Dune","releaseInfo":"1984"},
			{"id":"../x","name":"Bad number","releaseInfo":"1984"}]}`,
		"/catalog/movie/top/search=Plan 9.json":            `{"metas":[{"id":"tt2","name":"Plan 9 in Color","releaseInfo":"1959"},{"id":"tt1","name":"Plan 9","releaseInfo":"1957"}]}`,
		"/catalog/movie/top/search=F1.json":                `{"metas":[{"id":"tt4","name":"F1","releaseInfo":"2010"},{"id":"tt3","name":"F1: The Movie","releaseInfo":"2025"}]}`,
		"/catalog/movie/top/search=Wonder Woman.json":      `{"metas":[{"id":"tt0451279","name":"Wonder Woman","releaseInfo":"2017"}]}`,
		"/catalog/movie/top/search=Wonder Woman 1984.json": `{"metas":[{"id":"tt0451279","name":"Wonder Woman","releaseInfo":"2017"},{"id":"tt7126948","name":"Wonder Woman 1984","releaseInfo":"2020"}]}`,
	})
	for name, want := range map[string]string{
		"Dune.1984.1080p.mkv":              "tt0087182",
		"Dune.mkv":                         "tt1160419",
		"Plan 9 (1959).avi":                "tt1",
		"F1.2025.2160p.WEB-DL.mkv":         "tt3",
		"Wonder.Woman.1984.1080p.WEB.mkv":  "tt7126948",
		"Wonder.Woman.2017.1080p.BluRay.x": "tt0451279",
	} {
		got, err := c.Search(context.Background(), Parse(name))
		if err != nil || len(got) == 0 || got[0].ID != want {
			t.Errorf("%s: got %v, %v, want %s first", name, got, err, want)
		}
		if len(got) > 2 {
			t.Errorf("%s: a movie is in the list twice, or has a bad number: %v", name, got)
		}
	}
}

func TestListPutsTheSameReleaseFirst(t *testing.T) {
	c := fake(t, map[string]string{"/subtitles/movie/tt1.json": `{"subtitles":[
		{"id":"cam","lang":"ind","url":"https://a.example.org/1","movieReleaseName":"Film.2023.1080p.HDTS.x264"},
		{"id":"sign","lang":"ind","url":"https://a.example.org/2","movieReleaseName":"Sign language part for bluray version"},
		{"id":"web","lang":"ind","url":"https://a.example.org/3","movieReleaseName":"Film.2023.720p.WEB-DL.x265-Pahe"},
		{"id":"bluray","lang":"ind","url":"https://a.example.org/4","movieReleaseName":"Film 2023 WEB-DL & Blu-ray"},
		{"id":"same","lang":"ind","url":"https://a.example.org/5","movieReleaseName":"","subtitleFileName":"Film.2023.2160p.UHD.BluRay.HDR10-GHD.srt"},
		{"id":"english","lang":"eng","url":"https://a.example.org/6","movieReleaseName":"Film.2023.2160p.UHD.BluRay.HDR10-GHD"},
		{"id":"elsewhere","lang":"ind","url":"https://example.org.evil.net/7","movieReleaseName":"Film"},
		{"id":"file","lang":"ind","url":"file:///etc/passwd","movieReleaseName":"Film"}]}`})
	got, err := c.List(context.Background(), "tt1", Parse("Film.2023.2160p.BluRay.REMUX.HDR10-GHD.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range got {
		ids = append(ids, s.ID)
	}
	if s := strings.Join(ids, " "); s != "same bluray web cam sign" {
		t.Errorf("got the order %s", s)
	}
	if s := strings.Join(got[0].Same, ", "); s != "BluRay, 2160p, HDR, GHD" {
		t.Errorf("got the shared traits %q", s)
	}
	if _, err := c.List(context.Background(), "tt1/../x", Name{}); err == nil {
		t.Error("a bad movie number must fail")
	}
	if _, err := c.List(context.Background(), "tt2", Name{}); err == nil {
		t.Error("an error of the service must not look like an empty list")
	}
}

func TestRepair(t *testing.T) {
	for text, want := range map[string]string{
		"HolÃ\u00a0!": "Holà!",
		"\ufeffTidak â€¦ â€œyaâ€\u009d": "Tidak … “ya”",
		"Holà, “ya” …":                  "Holà, “ya” …", // correct texts stay
		"Tidak apa-apa":                 "Tidak apa-apa",
		"♪ Ã© ♪":                        "♪ Ã© ♪", // not sure, so no change
	} {
		if got := string(repair([]byte(text))); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestUnzip(t *testing.T) {
	path, dir := filepath.Join(t.TempDir(), "a.zip"), t.TempDir()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, name := range []string{"readme.html", "a/Film.2023.WEB.srt", `..\..\Film.2023.BluRay.srt`, "../../evil:name?.srt", "__MACOSX/._Film.srt"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(name))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	got, err := Unzip(path, dir, []string{".srt"}, Parse("Film.2023.1080p.BluRay.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range got {
		if rel, err := filepath.Rel(dir, p); err != nil || strings.HasPrefix(rel, "..") {
			t.Errorf("%s is outside of the folder", p)
		}
		names = append(names, filepath.Base(p))
	}
	if s := strings.Join(names, ", "); s != "Film.2023.BluRay.srt, evil name.srt, Film.2023.WEB.srt" {
		t.Errorf("got %s", s)
	}
}

// SUBPAS_LIVE=1 go test -run Live -v ./internal/find asks the real services.
func TestLive(t *testing.T) {
	if os.Getenv("SUBPAS_LIVE") == "" {
		t.Skip("set SUBPAS_LIVE=1 to use the internet")
	}
	c := New("SubPas/test")
	for _, name := range []string{
		"Oppenheimer.2023.2160p.UHD.BluRay.REMUX.HDR10.HEVC.DTS-HD.MA.5.1-GHD.mkv",
		"Dune.Part.Two.2024.2160p.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-FLUX.mkv",
		"Pengabdi.Setan.2017.1080p.BluRay.mkv",
		"Wonder.Woman.1984.1080p.mkv",
	} {
		n := Parse(name)
		movies, err := c.Search(context.Background(), n)
		if err != nil || len(movies) == 0 {
			t.Fatalf("%s: %v, %v", n, movies, err)
		}
		subs, err := c.List(context.Background(), movies[0].ID, n)
		if err != nil || len(subs) == 0 {
			t.Fatalf("%s: %v, %v", movies[0].Name, subs, err)
		}
		data, err := c.Download(context.Background(), subs[0])
		t.Logf("%s -> %s (%s), %d movies, %d bytes, %v", n, movies[0].Name, movies[0].Year, len(movies), len(data), err)
		for _, s := range subs {
			t.Logf("    %-75.75s %v", s.Release, s.Same)
		}
	}
}
