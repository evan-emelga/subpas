// Package subtitle reads, retimes and writes subtitle files.
//
// SRT and ASS/SSA keep their format. Every other text format (MicroDVD, MPL2,
// SubViewer, TMPlayer, WebVTT) is converted to SRT, because Kodi and MPC both
// read SRT without extra settings.
package subtitle

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// ErrUnsupported means that the file is not a text subtitle that we can read.
var ErrUnsupported = errors.New("not a supported text subtitle")

// MaxTime is the latest time that a real subtitle can have. Some files have a
// junk line at 99:59:59, and a search that long needs too much memory.
const MaxTime = 12 * time.Hour

func (c Cue) valid() bool { return c.Start >= 0 && c.End > c.Start && c.End <= MaxTime }

// Cue is one subtitle line on the screen.
type Cue struct {
	Start, End time.Duration
	Text       string
	line       int // index in File.lines, ASS only
}

// File is a parsed subtitle. Change the times in Cues, then call Bytes.
type File struct {
	Cues []Cue
	ass  *assDoc // nil unless the source is ASS/SSA
}

// Load reads a subtitle file. videoFPS is used only for frame-based formats
// that do not state their own frame rate. Use 0 if it is unknown.
func Load(path string, videoFPS float64) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data, videoFPS)
}

// Parse detects the format from the content, because downloaded files often
// have the wrong extension.
func Parse(data []byte, videoFPS float64) (*File, error) {
	if !looksLikeText(data) {
		return nil, ErrUnsupported
	}
	text := strings.ReplaceAll(decode(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")

	if f := parseASS(lines); f != nil {
		return f, nil
	}
	for _, parse := range []func([]string, float64) []Cue{
		parseSRT, parseMicroDVD, parseMPL2, parseSubViewer, parseTMPlayer,
	} {
		if cues := parse(lines, videoFPS); len(cues) > 0 {
			sort.SliceStable(cues, func(i, j int) bool { return cues[i].Start < cues[j].Start })
			return &File{Cues: cues}, nil
		}
	}
	return nil, ErrUnsupported
}

// Ext is the file extension that matches Bytes.
func (f *File) Ext() string {
	if f.ass != nil {
		return f.ass.ext
	}
	return ".srt"
}

// Bytes returns the file as UTF-8 with a byte order mark and Windows line
// ends. Old MPC versions need the mark to detect UTF-8, and Kodi accepts it.
func (f *File) Bytes() []byte {
	var b bytes.Buffer
	b.WriteString("\ufeff")
	if f.ass != nil {
		f.ass.write(&b, f.Cues)
		return b.Bytes()
	}
	n := 0
	for _, c := range f.Cues {
		if c.End <= 0 { // moved before the start of the video
			continue
		}
		n++
		fmt.Fprintf(&b, "%d\r\n%s --> %s\r\n%s\r\n\r\n", n,
			srtTime(c.Start), srtTime(c.End), strings.ReplaceAll(c.Text, "\n", "\r\n"))
	}
	return b.Bytes()
}

func srtTime(d time.Duration) string {
	ms := max(d, 0).Round(time.Millisecond).Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func looksLikeText(data []byte) bool {
	if hasUTF16BOM(data) {
		return true
	}
	head := data[:min(len(data), 4096)]
	return len(head) > 0 && bytes.Count(head, []byte{0}) == 0
}

func hasUTF16BOM(b []byte) bool {
	return bytes.HasPrefix(b, []byte{0xff, 0xfe}) || bytes.HasPrefix(b, []byte{0xfe, 0xff})
}

func decode(data []byte) string {
	if hasUTF16BOM(data) {
		if out, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(data); err == nil {
			return string(out)
		}
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if utf8.Valid(data) {
		return string(data)
	}
	// Indonesian and English subtitles that are not UTF-8 are Windows-1252.
	out, err := charmap.Windows1252.NewDecoder().Bytes(data)
	if err != nil {
		return strings.ToValidUTF8(string(data), "?")
	}
	return string(out)
}
