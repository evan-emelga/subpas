package subtitle

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// assDoc keeps the original lines, so that styles, fonts and positions stay
// exactly the same. Only the two time fields change.
type assDoc struct {
	lines            []string
	ext              string
	startCol, endCol int
	columns          int
}

var assClock = regexp.MustCompile(`^\s*(\d+):(\d{1,2}):(\d{1,2})[.:](\d{1,3})\s*$`)

func parseASS(lines []string) *File {
	doc := &assDoc{lines: lines, ext: ".ass", startCol: 1, endCol: 2, columns: 10}
	f := &File{ass: doc}
	inEvents, isASS := false, false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		lower := strings.ToLower(t)
		switch {
		case strings.HasPrefix(t, "["):
			inEvents = lower == "[events]"
			isASS = isASS || inEvents || lower == "[script info]"
			if lower == "[v4 styles]" {
				doc.ext = ".ssa"
			}
		case inEvents && strings.HasPrefix(lower, "format:"):
			cols := strings.Split(lower[len("format:"):], ",")
			doc.columns = len(cols)
			for n, c := range cols {
				switch strings.TrimSpace(c) {
				case "start":
					doc.startCol = n
				case "end":
					doc.endCol = n
				}
			}
		case inEvents && strings.HasPrefix(lower, "dialogue:"):
			fields := strings.SplitN(l[strings.Index(l, ":")+1:], ",", doc.columns)
			if len(fields) < doc.columns {
				continue
			}
			start, ok1 := parseAssClock(fields[doc.startCol])
			end, ok2 := parseAssClock(fields[doc.endCol])
			c := Cue{Start: start, End: end, Text: fields[doc.columns-1], line: i}
			if ok1 && ok2 && c.valid() {
				f.Cues = append(f.Cues, c)
			}
		}
	}
	if !isASS || len(f.Cues) == 0 {
		return nil
	}
	return f
}

func parseAssClock(s string) (time.Duration, bool) {
	m := assClock.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	return clock(m[1:5]), true
}

func (d *assDoc) write(b *bytes.Buffer, cues []Cue) {
	byLine := make(map[int]Cue, len(cues))
	for _, c := range cues {
		byLine[c.line] = c
	}
	for i, l := range d.lines {
		if c, ok := byLine[i]; ok {
			if c.End <= 0 {
				continue
			}
			colon := strings.Index(l, ":") + 1
			fields := strings.SplitN(l[colon:], ",", d.columns)
			fields[d.startCol] = assTime(c.Start)
			fields[d.endCol] = assTime(c.End)
			l = l[:colon] + strings.Join(fields, ",")
		}
		b.WriteString(l)
		if i < len(d.lines)-1 {
			b.WriteString("\r\n")
		}
	}
}

func assTime(d time.Duration) string {
	cs := max(d, 0).Round(10*time.Millisecond).Milliseconds() / 10
	return strconv.FormatInt(cs/360000, 10) + fmt.Sprintf(":%02d:%02d.%02d", cs/6000%60, cs/100%60, cs%100)
}
