// Package job runs the complete work for one video and one subtitle.
package job

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/evan-emelga/subpas/internal/align"
	"github.com/evan-emelga/subpas/internal/media"
	"github.com/evan-emelga/subpas/internal/speech"
	"github.com/evan-emelga/subpas/internal/subtitle"
)

// Stage names a step for the progress display.
type Stage string

const (
	Reading   Stage = "reading"   // looks for subtitle tracks in the video
	Listening Stage = "listening" // looks for speech in the audio
	Comparing Stage = "comparing"
	Checking  Stage = "checking"
)

// Method says what the subtitle was compared with.
type Method string

const (
	FromTrack Method = "track"
	FromAudio Method = "audio"
)

const (
	checkPoints  = 8
	sampleLength = 60.0 // seconds of audio for one check point
	// People who time subtitles show a line a little before the voice starts.
	// This is the average for the 5 films in the tests.
	leadIn = 0.12
	// A track with fewer lines than this does not hold the full dialogue.
	minTrackCues = 40
)

var ErrNoAudio = errors.New("the video has no audio track and no usable subtitle track")

// Part is a section of the film that needs its own time shift.
type Part struct {
	From  float64 `json:"from"`  // seconds in the video
	Shift float64 `json:"shift"` // seconds; positive moves lines later
}

// Match is the result of Run. Save and Combine use it.
type Match struct {
	Info     *media.Info
	Method   Method
	Sure     bool
	Ratio    float64
	Parts    []Part
	Checks   []align.Check
	Lines    int
	Language string

	file    *subtitle.File
	fixed   []align.Span
	written []byte // the last content that Save wrote
}

// Run finds the time correction. It changes no files.
func Run(ctx context.Context, video, sub string, progress func(Stage, float64)) (*Match, error) {
	info, err := media.Probe(ctx, video)
	if err != nil {
		return nil, err
	}
	file, err := subtitle.Load(sub, info.FPS)
	if err != nil {
		return nil, err
	}
	m := &Match{Info: info, Lines: len(file.Cues), Language: file.Language(), file: file}

	if len(info.FullSubs()) > 0 {
		ok, err := m.fromTrack(ctx, progress)
		if err != nil {
			return nil, err
		}
		if ok {
			return m, nil
		}
	}
	if len(info.Audio) == 0 {
		return nil, ErrNoAudio
	}
	return m, m.fromAudio(ctx, progress)
}

// fromTrack compares with the subtitle tracks in the video. It returns false
// when no track fits, or when the audio shows that the track itself is wrong.
func (m *Match) fromTrack(ctx context.Context, progress func(Stage, float64)) (bool, error) {
	progress(Reading, 0)
	tracks, err := media.SubtitleTimes(ctx, m.Info, func(f float64) { progress(Reading, f) })
	if err != nil {
		return false, err
	}
	progress(Comparing, 0)
	var best align.Result
	for _, s := range m.Info.FullSubs() {
		cues := tracks[s.Index]
		if len(cues) < minTrackCues || ctx.Err() != nil {
			continue
		}
		if r, err := align.Align(align.FromCues(cues), m.spans()); err == nil && r.Score > best.Score {
			best = r
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !best.Sure() {
		return false, nil
	}
	m.use(FromTrack, best, 0)
	if len(m.Info.Audio) == 0 {
		return true, nil
	}

	if m.Checks, err = m.sample(ctx, progress); err != nil {
		return false, err
	}
	return !contradicts(m.Checks), nil
}

// fromAudio compares with the speech in the full audio track.
func (m *Match) fromAudio(ctx context.Context, progress func(Stage, float64)) error {
	progress(Listening, 0)
	signal, err := m.listen(ctx, 0, 0, func(seconds float64) {
		if m.Info.Duration > 0 {
			progress(Listening, min(seconds/m.Info.Duration, 1))
		}
	})
	if err != nil {
		return err
	}
	progress(Comparing, 0)
	r, err := align.Align(signal, m.spans())
	if err != nil {
		return err
	}
	m.use(FromAudio, r, leadIn)
	progress(Checking, 0)
	m.Checks = align.Verify(signal, m.voice(), checkPoints)
	if contradicts(m.Checks) {
		m.Sure = false
	}
	return nil
}

// sample listens to short pieces of the film and measures the error in each.
func (m *Match) sample(ctx context.Context, progress func(Stage, float64)) ([]align.Check, error) {
	var out []align.Check
	cues := m.voice()
	for n := range checkPoints {
		progress(Checking, float64(n)/checkPoints)
		width := m.Info.Duration / checkPoints
		start, part := busiest(cues, float64(n)*width, float64(n+1)*width)
		if len(part) < 6 {
			continue
		}
		signal, err := m.listen(ctx, start, sampleLength, nil)
		if err != nil {
			return nil, err
		}
		out = append(out, align.Measure(signal, start, part))
	}
	return out, nil
}

// busiest finds the sample between from and to that has the most lines.
func busiest(cues []align.Span, from, to float64) (start float64, part []align.Span) {
	for i, c := range cues {
		if c.Start < from+align.Reach || c.Start > to {
			continue
		}
		begin, j := c.Start-align.Reach, i
		for j < len(cues) && cues[j].End < begin+sampleLength-align.Reach {
			j++
		}
		if j-i > len(part) {
			start, part = begin, cues[i:j]
		}
	}
	return start, part
}

func (m *Match) listen(ctx context.Context, start, length float64, onRead func(float64)) (align.Signal, error) {
	audio, err := media.Speech(ctx, m.Info, start, length)
	if err != nil {
		return align.Signal{}, err
	}
	values, err := speech.Detect(ctx, audio, onRead)
	if closeErr := audio.Close(); err == nil {
		err = closeErr
	}
	return align.Signal{Values: values, Step: float64(speech.ChunkSize) / speech.SampleRate}, err
}

// contradicts tells whether more points are out of sync than in sync.
func contradicts(checks []align.Check) bool {
	ok, off := 0, 0
	for _, c := range checks {
		switch {
		case c.OK():
			ok++
		case c.Off():
			off++
		}
	}
	return off > ok
}

func (m *Match) spans() []align.Span {
	out := make([]align.Span, len(m.file.Cues))
	for i, c := range m.file.Cues {
		out[i] = align.Span{Start: c.Start.Seconds(), End: c.End.Seconds()}
	}
	return out
}

func (m *Match) use(method Method, r align.Result, lead float64) {
	m.Method, m.Sure, m.Ratio, m.Parts, m.Checks = method, r.Sure(), r.Ratio, nil, nil
	m.fixed = m.spans()
	next := 0
	for i := range m.fixed {
		c := &m.fixed[i]
		before, offset := c.Start, r.At(i)-lead
		c.Start, c.End = c.Start*r.Ratio+offset, c.End*r.Ratio+offset
		if next < len(r.Segments) && r.Segments[next].First == i {
			m.Parts = append(m.Parts, Part{From: c.Start, Shift: c.Start - before})
			next++
		}
	}
}

// Starts returns the corrected start times in seconds.
func (m *Match) Starts() []float64 {
	out := make([]float64, len(m.fixed))
	for i, c := range m.fixed {
		out[i] = c.Start
	}
	return out
}

// voice returns the corrected lines at the time of the voice, without leadIn.
func (m *Match) voice() []align.Span {
	out := make([]align.Span, len(m.fixed))
	for i, c := range m.fixed {
		out[i] = align.Span{Start: c.Start + leadIn, End: c.End + leadIn}
	}
	return out
}

// Saved tells where the files are.
type Saved struct {
	Path   string `json:"path"`
	Backup string `json:"backup"` // empty when there was nothing to keep
}

// Save writes the corrected subtitle next to the video, with the same name.
// nudge is an extra shift from the user. If another file has that name, Save
// keeps it as a backup that ends in ".bak", which players ignore.
func (m *Match) Save(nudge time.Duration) (Saved, error) {
	out := Saved{Path: withoutExt(m.Info.Path) + m.file.Ext()}
	data := m.render(nudge)
	if old, err := os.ReadFile(out.Path); err == nil && !bytes.Equal(old, m.written) && !bytes.Equal(old, data) {
		if out.Backup, err = backup(out.Path, old); err != nil {
			return Saved{}, err
		}
	}
	if err := replace(out.Path, data); err != nil {
		return Saved{}, err
	}
	m.written = data
	return out, nil
}

// Combine makes a new MKV that holds the video and the corrected subtitle.
func (m *Match) Combine(ctx context.Context, nudge time.Duration, progress func(float64)) (string, error) {
	tmp, err := os.CreateTemp("", "subpas-*"+m.file.Ext())
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(m.render(nudge))
	if err := errors.Join(err, tmp.Close()); err != nil {
		return "", err
	}
	out := withoutExt(m.Info.Path) + ".subtitled.mkv"
	return out, media.AddSubtitle(ctx, m.Info, tmp.Name(), m.Language, out, progress)
}

func (m *Match) render(nudge time.Duration) []byte {
	copied := *m.file
	copied.Cues = append([]subtitle.Cue(nil), m.file.Cues...)
	for i := range copied.Cues {
		copied.Cues[i].Start = seconds(m.fixed[i].Start) + nudge
		copied.Cues[i].End = seconds(m.fixed[i].End) + nudge
	}
	return copied.Bytes()
}

func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

func withoutExt(path string) string { return strings.TrimSuffix(path, filepath.Ext(path)) }

// replace writes a new file first, so that a full disk or a crash cannot leave
// half a subtitle.
func replace(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "subpas-*.part")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	// The TV box must be able to read the file.
	err = errors.Join(err, tmp.Chmod(0o644), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

func backup(path string, data []byte) (string, error) {
	for n := 1; n < 100; n++ {
		name := path + ".bak"
		if n > 1 {
			name = fmt.Sprintf("%s.bak%d", path, n)
		}
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		return name, errors.Join(err, f.Close())
	}
	return "", fmt.Errorf("too many backups of %s", path)
}
