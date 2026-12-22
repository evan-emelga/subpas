// Package media reads video files with ffmpeg. It never re-encodes video.
package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/evan-emelga/subpas/internal/align"
	"github.com/evan-emelga/subpas/internal/subtitle"
)

// Stream is one audio or subtitle track.
type Stream struct {
	Index    int
	Codec    string
	Language string
	Title    string
	Default  bool
	Forced   bool
	Channels int
	Layout   string
}

// Info describes a video file.
type Info struct {
	Path     string
	Size     int64
	Duration float64 // seconds
	Start    float64 // time stamp of the first frame, in seconds
	Codec    string
	Width    int
	Height   int
	FPS      float64
	HDR      string // "", "HDR10", "HLG" or "Dolby Vision"
	Audio    []Stream
	Subs     []Stream
}

// tool finds a program that ships with the app. Developers can use the one
// from PATH.
func tool(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if self, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(self); err == nil {
			self = real
		}
		dir := filepath.Dir(self)
		for _, p := range []string{filepath.Join(dir, name), filepath.Join(dir, "..", "Resources", name)} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return name
}

func command(ctx context.Context, name string, args ...string) (*exec.Cmd, *tail) {
	cmd := exec.CommandContext(ctx, tool(name), args...)
	hideWindow(cmd)
	t := &tail{}
	cmd.Stderr = t
	return cmd, t
}

// tail keeps the end of the error output for messages.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 2000 {
		t.b = append([]byte(nil), t.b[len(t.b)-2000:]...)
	}
	return len(p), nil
}

func failure(ctx context.Context, name string, err error, t *tail) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if msg := strings.TrimSpace(string(t.b)); msg != "" {
		return fmt.Errorf("%s: %w: %s", name, err, msg)
	}
	return fmt.Errorf("%s: %w", name, err)
}

// Probe reads the list of tracks.
func Probe(ctx context.Context, path string) (*Info, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	cmd, errs := command(ctx, "ffprobe", "-v", "error", "-of", "json", "-show_format", "-show_streams", path)
	out, err := cmd.Output()
	if err != nil {
		return nil, failure(ctx, "ffprobe", err, errs)
	}
	info, err := parseProbe(out)
	if err != nil {
		return nil, err
	}
	info.Path, info.Size = path, st.Size()
	return info, nil
}

func parseProbe(data []byte) (*Info, error) {
	var p struct {
		Streams []struct {
			Index       int               `json:"index"`
			Codec       string            `json:"codec_name"`
			Type        string            `json:"codec_type"`
			Width       int               `json:"width"`
			Height      int               `json:"height"`
			Transfer    string            `json:"color_transfer"`
			Rate        string            `json:"avg_frame_rate"`
			Channels    int               `json:"channels"`
			Layout      string            `json:"channel_layout"`
			Disposition map[string]int    `json:"disposition"`
			Tags        map[string]string `json:"tags"`
			SideData    []struct {
				Type string `json:"side_data_type"`
			} `json:"side_data_list"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
			Start    string `json:"start_time"`
		} `json:"format"`
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("ffprobe: %w", err)
	}
	info := &Info{}
	info.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	info.Start, _ = strconv.ParseFloat(p.Format.Start, 64)
	for _, s := range p.Streams {
		track := Stream{
			Index: s.Index, Codec: s.Codec, Channels: s.Channels, Layout: s.Layout,
			Language: s.Tags["language"], Title: s.Tags["title"],
			Default: s.Disposition["default"] == 1, Forced: s.Disposition["forced"] == 1,
		}
		switch s.Type {
		case "audio":
			info.Audio = append(info.Audio, track)
		case "subtitle":
			info.Subs = append(info.Subs, track)
		case "video":
			if info.Codec != "" || s.Disposition["attached_pic"] == 1 {
				continue
			}
			info.Codec, info.Width, info.Height = s.Codec, s.Width, s.Height
			if n, d, ok := strings.Cut(s.Rate, "/"); ok {
				a, _ := strconv.ParseFloat(n, 64)
				b, _ := strconv.ParseFloat(d, 64)
				if b > 0 {
					info.FPS = a / b
				}
			}
			switch s.Transfer {
			case "smpte2084":
				info.HDR = "HDR10"
			case "arib-std-b67":
				info.HDR = "HLG"
			}
			for _, d := range s.SideData {
				if strings.HasPrefix(d.Type, "DOVI") {
					info.HDR = "Dolby Vision"
				}
			}
		}
	}
	return info, nil
}

var (
	partialTrack = regexp.MustCompile(`(?i)forced|sign|song|comment|lyric`)
	commentary   = regexp.MustCompile(`(?i)comment|description|descriptive`)
	hasCenter    = regexp.MustCompile(`^(3\.[01]|4\.[01]|5\.[01]|6\.[01]|7\.[01])`)
)

// FullSubs returns the tracks that can hold all dialogue.
func (i *Info) FullSubs() []Stream {
	var out []Stream
	for _, s := range i.Subs {
		if !s.Forced && !partialTrack.MatchString(s.Title) {
			out = append(out, s)
		}
	}
	return out
}

// SubtitleTimes reads when each line of each subtitle track is on the screen.
// It does not decode the track, so it also works for Blu-ray picture subtitles.
func SubtitleTimes(ctx context.Context, info *Info, progress func(float64)) (map[int][]align.Span, error) {
	cmd, errs := command(ctx, "ffprobe", "-v", "error", "-select_streams", "s",
		"-show_entries", "packet=stream_index,pts_time,duration_time,size", "-of", "compact=p=0", info.Path)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, failure(ctx, "ffprobe", err, errs)
	}
	packets := map[int][]packet{}
	for sc := bufio.NewScanner(stdout); sc.Scan(); {
		stream, p, ok := parsePacket(sc.Text())
		if !ok {
			continue
		}
		p.start -= info.Start
		packets[stream] = append(packets[stream], p)
		if info.Duration > 0 {
			progress(min(p.start/info.Duration, 1))
		}
	}
	if err := cmd.Wait(); err != nil {
		return nil, failure(ctx, "ffprobe", err, errs)
	}
	out := map[int][]align.Span{}
	for _, s := range info.Subs {
		out[s.Index] = toSpans(packets[s.Index], s.Codec)
	}
	return out, nil
}

type packet struct {
	start, duration float64
	size            int
}

func parsePacket(line string) (stream int, p packet, ok bool) {
	fields := 0
	for kv := range strings.SplitSeq(line, "|") {
		k, v, _ := strings.Cut(kv, "=")
		var err error
		switch k {
		case "stream_index":
			stream, err = strconv.Atoi(v)
			fields++
		case "pts_time":
			p.start, err = strconv.ParseFloat(v, 64)
			fields++
		case "duration_time":
			p.duration, _ = strconv.ParseFloat(v, 64) // "N/A" for some tracks
		case "size":
			p.size, _ = strconv.Atoi(v)
		}
		if err != nil {
			return 0, p, false
		}
	}
	return stream, p, fields == 2
}

func toSpans(packets []packet, codec string) []align.Span {
	var out []align.Span
	for i, p := range packets {
		end := p.start + p.duration
		switch codec {
		case "hdmv_pgs_subtitle":
			// A picture stays until the next packet. Small packets only clear
			// the screen.
			if p.size < 200 {
				continue
			}
			end = p.start + 6
			if i+1 < len(packets) {
				end = min(end, packets[i+1].start)
			}
		case "mov_text":
			if p.size <= 2 { // an empty text fills the pause between lines
				continue
			}
		}
		if p.duration <= 0 && end == p.start {
			end = p.start + 3
			if i+1 < len(packets) {
				end = min(end, packets[i+1].start)
			}
		}
		if end > p.start && p.start >= 0 && end <= subtitle.MaxTime.Seconds() {
			out = append(out, align.Span{Start: p.start, End: end})
		}
	}
	return out
}

// Speech opens the audio as 16 kHz mono samples. A length of 0 means "to the
// end". Read until EOF, then call Close.
func Speech(ctx context.Context, info *Info, start, length float64) (io.ReadCloser, error) {
	if len(info.Audio) == 0 {
		return nil, fmt.Errorf("the video has no audio track")
	}
	track := dialogueTrack(info.Audio)
	args := []string{"-v", "error", "-nostdin"}
	if track.Codec == "dts" {
		args = append(args, "-core_only", "1") // skip the lossless part of DTS-HD
	}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	if length > 0 {
		args = append(args, "-t", strconv.FormatFloat(length, 'f', 3, 64))
	}
	// first_pts and async keep the audio on the time line of the video, also
	// when the track starts late or has a hole.
	filter := "aresample=16000:async=1:first_pts=0"
	if hasCenter.MatchString(track.Layout) {
		// Films put dialogue in the center speaker, and music in the others.
		filter = "pan=mono|c0=0.7*FC+0.15*FL+0.15*FR," + filter
	}
	// TrueHD has 1200 tiny blocks per second. Large blocks save 40% of the time.
	filter = "asetnsamples=n=4096:p=0," + filter
	args = append(args, "-i", info.Path, "-map", "0:"+strconv.Itoa(track.Index), "-vn", "-sn", "-dn",
		"-af", filter, "-ac", "1", "-f", "s16le", "-c:a", "pcm_s16le", "pipe:1")
	cmd, errs := command(ctx, "ffmpeg", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, failure(ctx, "ffmpeg", err, errs)
	}
	return &process{ReadCloser: out, wait: func() error {
		if err := cmd.Wait(); err != nil {
			return failure(ctx, "ffmpeg", err, errs)
		}
		return nil
	}}, nil
}

type process struct {
	io.ReadCloser
	wait func() error
}

func (p *process) Close() error {
	_, _ = io.Copy(io.Discard, p.ReadCloser)
	return p.wait()
}

func dialogueTrack(tracks []Stream) Stream {
	best, bestScore := tracks[0], -1
	for _, t := range tracks {
		score := 0
		if !commentary.MatchString(t.Title) {
			score += 2
		}
		if t.Default {
			score++
		}
		if score > bestScore {
			best, bestScore = t, score
		}
	}
	if best.Codec == "truehd" {
		// TrueHD is slow to decode. Blu-ray copies often have a second track
		// with the same sound in a simpler format.
		for _, t := range tracks {
			if t.Codec != "truehd" && t.Language == best.Language && !commentary.MatchString(t.Title) {
				return t
			}
		}
	}
	return best
}

// AddSubtitle copies all tracks to a new MKV and adds the subtitle as the
// default subtitle track. Video and audio data stay the same, bit for bit.
func AddSubtitle(ctx context.Context, info *Info, subtitlePath, language, out string, progress func(float64)) error {
	if free, err := freeSpace(filepath.Dir(out)); err == nil && free < info.Size+50<<20 {
		return &SpaceError{Need: info.Size + 50<<20, Free: free}
	}
	args := []string{"-v", "error", "-nostdin", "-y", "-i", info.Path, "-i", subtitlePath,
		"-map", "0:V", "-map", "0:a?", "-map", "1:0", "-map", "0:s?", "-map", "0:t?",
		"-map_metadata", "0", "-map_chapters", "0", "-c", "copy"}
	for n, s := range info.Subs {
		if s.Codec == "mov_text" { // MKV does not support the MP4 text format
			args = append(args, fmt.Sprintf("-c:s:%d", n+1), "srt")
		}
		if s.Default {
			args = append(args, fmt.Sprintf("-disposition:s:%d", n+1), "-default")
		}
	}
	// ffmpeg writes to a new file with a random name in the same folder.
	tmp, err := os.CreateTemp(filepath.Dir(out), "subpas-*.part")
	if err != nil {
		return err
	}
	part := tmp.Name()
	if err := errors.Join(tmp.Chmod(0o644), tmp.Close()); err != nil {
		_ = os.Remove(part)
		return err
	}
	if err := addSubtitle(ctx, info, args, language, part, progress); err != nil {
		_ = os.Remove(part)
		return err
	}
	return os.Rename(part, out)
}

func addSubtitle(ctx context.Context, info *Info, args []string, language, part string, progress func(float64)) error {
	args = append(args, "-disposition:s:0", "default", "-metadata:s:s:0", "language="+language,
		"-max_interleave_delta", "0", "-progress", "pipe:1", "-f", "matroska", part)

	cmd, errs := command(ctx, "ffmpeg", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return failure(ctx, "ffmpeg", err, errs)
	}
	for sc := bufio.NewScanner(stdout); sc.Scan(); {
		if v, ok := bytes.CutPrefix(sc.Bytes(), []byte("total_size=")); ok && info.Size > 0 {
			if n, err := strconv.ParseFloat(string(v), 64); err == nil {
				progress(min(n/float64(info.Size), 1))
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		return failure(ctx, "ffmpeg", err, errs)
	}
	return nil
}

// SpaceError means that the disk cannot hold a copy of the video.
type SpaceError struct{ Need, Free int64 }

func (e *SpaceError) Error() string {
	return fmt.Sprintf("the disk needs %.1f GB of free space, but has %.1f GB", float64(e.Need)/1e9, float64(e.Free)/1e9)
}
