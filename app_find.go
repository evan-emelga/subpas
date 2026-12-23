package main

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/evan-emelga/subpas/internal/find"
	"github.com/evan-emelga/subpas/internal/subtitle"
)

// Found is the answer to a search for the window.
type Found struct {
	Movies    []find.Movie    `json:"movies"` // empty when the caller selected a movie
	Movie     string          `json:"movie"`  // the selected movie
	Subtitles []find.Subtitle `json:"subtitles"`
}

// Title is the movie title and the year that the file name gives.
func (a *App) Title(video string) string { return find.Guess(video).String() }

// Find looks for Indonesian subtitles for a video. query is the text from the
// search field, or "" to use the file name. movie is the number of a movie from
// an earlier search, or "" for the best one.
func (a *App) Find(video, query, movie string) (Found, error) {
	name := find.Guess(video)
	wanted := name
	if strings.TrimSpace(query) != "" {
		wanted = find.Parse(query)
	}
	client := find.New(agent())
	out := Found{Movie: movie}
	if movie == "" {
		movies, err := client.Search(a.ctx, wanted)
		if err != nil || len(movies) == 0 {
			return out, err
		}
		out.Movies, out.Movie = movies, movies[0].ID
	}
	subs, err := client.List(a.ctx, out.Movie, name)
	if err != nil {
		return out, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.found == nil {
		a.found = map[string]find.Subtitle{}
	}
	for _, s := range subs {
		a.found[s.ID] = s
	}
	out.Subtitles = subs
	return out, nil
}

// Fetch downloads a subtitle that Find returned.
func (a *App) Fetch(id string) (File, error) {
	a.mu.Lock()
	s, ok := a.found[id]
	a.mu.Unlock()
	if !ok {
		return File{}, errors.New("this subtitle is not in the list")
	}
	ctx, done := a.begin()
	defer done()
	data, err := find.New(agent()).Download(ctx, s)
	if err != nil {
		return File{}, err
	}
	f, err := subtitle.Parse(data, 0)
	if err != nil {
		return File{}, err
	}
	dir, err := a.tempDir()
	if err != nil {
		return File{}, err
	}
	path, err := find.Store(dir, strings.TrimSuffix(s.Release, ".srt")+f.Ext(), data)
	if err != nil {
		return File{}, err
	}
	return inspect(ctx, path)
}

// OpenSubSource shows the search page of another site in the browser.
func (a *App) OpenSubSource(query string) {
	runtime.BrowserOpenURL(a.ctx, "https://subsource.net/search?q="+url.QueryEscape(find.Parse(query).Title))
}

// unzip returns the readable subtitles of a ZIP file.
func (a *App) unzip(path, video string) ([]File, error) {
	dir, err := a.tempDir()
	if err != nil {
		return nil, err
	}
	paths, err := find.Unzip(path, dir, subtitleTypes, find.Guess(video))
	if err != nil {
		return nil, errors.Join(subtitle.ErrUnsupported, err)
	}
	var out []File
	for _, p := range paths {
		if f, err := inspect(a.ctx, p); err == nil { // a .txt is often a readme file
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, subtitle.ErrUnsupported
	}
	return out, nil
}

// tempDir is a folder for downloads. The app removes it at the end.
func (a *App) tempDir() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.temp == "" {
		dir, err := os.MkdirTemp("", "subpas-")
		if err != nil {
			return "", err
		}
		a.temp = dir
	}
	return a.temp, nil
}

func isZip(path string) bool { return strings.EqualFold(filepath.Ext(path), ".zip") }
