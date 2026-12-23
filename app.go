package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/evan-emelga/subpas/internal/align"
	"github.com/evan-emelga/subpas/internal/find"
	"github.com/evan-emelga/subpas/internal/job"
	"github.com/evan-emelga/subpas/internal/media"
	"github.com/evan-emelga/subpas/internal/subtitle"
	"github.com/evan-emelga/subpas/internal/update"
)

var (
	videoTypes    = []string{".mkv", ".mp4", ".m4v", ".mov", ".avi", ".ts", ".m2ts", ".webm"}
	subtitleTypes = []string{".srt", ".ass", ".ssa", ".txt", ".sub", ".vtt"}
)

// App holds the state of the window. The window calls the exported methods.
type App struct {
	ctx context.Context

	mu     sync.Mutex
	cancel context.CancelFunc
	match  *job.Match
	output string // the file that Reveal shows
	found  map[string]find.Subtitle
	temp   string // folder for downloaded subtitles

	latest  *update.Release
	ready   *update.Update // nil if the app cannot install the latest version
	restart bool           // open the app again after the update

	lastStage string
	lastEvent time.Time
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go a.watchUpdates()
}

func (a *App) shutdown(context.Context) {
	a.Cancel()
	if a.temp != "" {
		_ = os.RemoveAll(a.temp)
	}
	a.applyUpdate()
}

// File describes one file for the window.
type File struct {
	Kind     string  `json:"kind"` // "video" or "subtitle"
	Path     string  `json:"path"`
	Name     string  `json:"name"`
	Size     int64   `json:"size"`
	Duration float64 `json:"duration"` // seconds
	Codec    string  `json:"codec"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	HDR      string  `json:"hdr"`
	Lines    int     `json:"lines"`
	Language string  `json:"language"`
}

// Opened returns the files that the user dragged onto the app icon.
func (a *App) Opened() []string {
	var out []string
	for _, p := range os.Args[1:] {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

// PickVideo and PickSubtitle open a file dialog. They return "" after Cancel.
func (a *App) PickVideo(title string) (string, error) { return a.pick(title, videoTypes) }
func (a *App) PickSubtitle(title string) (string, error) {
	return a.pick(title, append(slices.Clone(subtitleTypes), ".zip"))
}

func (a *App) pick(title string, types []string) (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   title,
		Filters: []runtime.FileFilter{{DisplayName: title, Pattern: "*" + strings.Join(types, ";*")}},
	})
}

// Inspect reads the details of dropped or selected files. When there is a video
// but no subtitle, it adds the subtitle from the same folder, if there is
// exactly one. A ZIP file gives all subtitles that are in it. video is the movie
// that is already in the window, or "".
func (a *App) Inspect(paths []string, video string) ([]File, error) {
	if i := slices.IndexFunc(paths, isVideo); i >= 0 {
		video = paths[i]
	}
	var out []File
	for _, p := range paths {
		if isZip(p) {
			files, err := a.unzip(p, video)
			if err != nil {
				return nil, err
			}
			out = append(out, files...)
			continue
		}
		f, err := inspect(a.ctx, p)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	if len(out) == 1 && out[0].Kind == "video" {
		if p := onlySubtitle(filepath.Dir(out[0].Path)); p != "" {
			if f, err := inspect(a.ctx, p); err == nil {
				out = append(out, f)
			}
		}
	}
	return out, nil
}

func inspect(ctx context.Context, path string) (File, error) {
	st, err := os.Stat(path)
	if err != nil {
		return File{}, err
	}
	f := File{Path: path, Name: filepath.Base(path), Size: st.Size()}
	ext := strings.ToLower(filepath.Ext(path))
	if slices.Contains(subtitleTypes, ext) {
		s, err := subtitle.Load(path, 0)
		if err != nil {
			return File{}, err
		}
		f.Kind, f.Lines, f.Language = "subtitle", len(s.Cues), s.Language()
		return f, nil
	}
	if !isVideo(path) {
		return File{}, errNotVideo
	}
	info, err := media.Probe(ctx, path)
	if err != nil || info.Codec == "" {
		return File{}, errNotVideo
	}
	f.Kind, f.Duration, f.Codec = "video", info.Duration, info.Codec
	f.Width, f.Height, f.HDR = info.Width, info.Height, info.HDR
	return f, nil
}

// isVideo checks the file type by name. Play gives the file to the system, which
// also decides by name, so a script must never pass as a video.
func isVideo(path string) bool {
	return slices.Contains(videoTypes, strings.ToLower(filepath.Ext(path)))
}

func onlySubtitle(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	found := ""
	for _, e := range entries {
		// .txt is often a readme file, so do not guess with it.
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || ext == ".txt" || !slices.Contains(subtitleTypes, ext) {
			continue
		}
		if found != "" {
			return ""
		}
		found = filepath.Join(dir, e.Name())
	}
	return found
}

// Point is one check point on the film strip.
type Point struct {
	Time  float64 `json:"time"`
	Error float64 `json:"error"`
	State string  `json:"state"` // "ok", "off" or "unclear"
}

// Result is the outcome of a match for the window.
type Result struct {
	Sure     bool       `json:"sure"`
	Method   job.Method `json:"method"`
	Ratio    float64    `json:"ratio"`
	Parts    []job.Part `json:"parts"`
	Points   []Point    `json:"points"`
	Duration float64    `json:"duration"`
	Lines    []float64  `json:"lines,omitempty"` // corrected start times
}

func newResult(m *job.Match) Result {
	r := Result{Sure: m.Sure, Method: m.Method, Ratio: m.Ratio, Parts: m.Parts, Duration: m.Info.Duration, Lines: m.Starts()}
	for _, c := range m.Checks {
		r.Points = append(r.Points, Point{Time: c.Time, Error: c.Error, State: state(c)})
	}
	return r
}

func state(c align.Check) string {
	switch {
	case c.OK():
		return "ok"
	case c.Off():
		return "off"
	}
	return "unclear"
}

// Match finds the time correction. It sends "progress" events.
func (a *App) Match(video, sub string) (Result, error) {
	if !isVideo(video) {
		return Result{}, errNotVideo
	}
	ctx, done := a.begin()
	defer done()
	m, err := job.Run(ctx, video, sub, func(s job.Stage, f float64) { a.progress(string(s), f) })
	if err != nil {
		return Result{}, err
	}
	a.mu.Lock()
	a.match = m
	a.mu.Unlock()
	return newResult(m), nil
}

// Save writes the subtitle file. nudge is in milliseconds.
func (a *App) Save(nudge int) (job.Saved, error) {
	m, err := a.current()
	if err != nil {
		return job.Saved{}, err
	}
	saved, err := m.Save(time.Duration(nudge) * time.Millisecond)
	if err == nil {
		a.setOutput(saved.Path)
	}
	return saved, err
}

// Combine makes one MKV file with the subtitle inside.
func (a *App) Combine(nudge int) (string, error) {
	m, err := a.current()
	if err != nil {
		return "", err
	}
	ctx, done := a.begin()
	defer done()
	out, err := m.Combine(ctx, time.Duration(nudge)*time.Millisecond, func(f float64) { a.progress("combining", f) })
	if err == nil {
		a.setOutput(out)
	}
	return out, err
}

// Cancel stops the current work.
func (a *App) Cancel() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
}

// Play opens the video in the default player.
func (a *App) Play() error {
	m, err := a.current()
	if err != nil {
		return err
	}
	if !isVideo(m.Info.Path) {
		return errNotVideo
	}
	return openFile(m.Info.Path)
}

// Reveal shows the last saved file in its folder.
func (a *App) Reveal() error {
	a.mu.Lock()
	path := a.output
	a.mu.Unlock()
	if path == "" {
		return errNoMatch
	}
	return revealFile(path)
}

func (a *App) begin() (context.Context, func()) {
	ctx, cancel := context.WithCancel(a.ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
	a.cancel = cancel
	return ctx, cancel
}

// progress tells the window about a new stage at once, and about small steps at
// most 5 times per second.
func (a *App) progress(stage string, fraction float64) {
	a.mu.Lock()
	skip := stage == a.lastStage && time.Since(a.lastEvent) < 200*time.Millisecond
	if !skip {
		a.lastStage, a.lastEvent = stage, time.Now()
	}
	a.mu.Unlock()
	if skip {
		return
	}
	runtime.EventsEmit(a.ctx, "progress", stage, fraction)
}

func (a *App) current() (*job.Match, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.match == nil {
		return nil, errNoMatch
	}
	return a.match, nil
}

func (a *App) setOutput(path string) {
	a.mu.Lock()
	a.output = path
	a.mu.Unlock()
}

var (
	errNotVideo = errors.New("not a video file")
	errNoMatch  = errors.New("no match yet")
)

// Problem is an error that the window can translate.
type Problem struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// formatError returns a Problem as JSON text. The window gets each error as the
// text of a JavaScript Error, so an object loses its fields on the way.
func formatError(err error) any {
	var space *media.SpaceError
	code := "other"
	switch {
	case errors.Is(err, context.Canceled):
		code = "canceled"
	case errors.Is(err, subtitle.ErrUnsupported):
		code = "subtitle"
	case errors.Is(err, errNotVideo):
		code = "video"
	case errors.Is(err, job.ErrNoAudio):
		code = "audio"
	case errors.Is(err, align.ErrTooShort):
		code = "short"
	case errors.As(err, &space):
		code = "space"
	case errors.Is(err, fs.ErrPermission):
		code = "permission"
	case errors.Is(err, fs.ErrNotExist):
		code = "missing"
	}
	text, _ := json.Marshal(Problem{Code: code, Detail: err.Error()}) // two strings cannot fail
	return string(text)
}
