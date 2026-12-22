package subtitle

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

const defaultFPS = 24000.0 / 1001

var (
	// Also matches WebVTT, where the hours are optional.
	srtTiming = regexp.MustCompile(`^\s*(?:(\d+)\s*:)?\s*(\d{1,2})\s*:\s*(\d{1,2})\s*[,.:]\s*(\d{1,3})\s*-+>\s*(?:(\d+)\s*:)?\s*(\d{1,2})\s*:\s*(\d{1,2})\s*[,.:]\s*(\d{1,3})`)
	digits    = regexp.MustCompile(`^\s*\d+\s*$`)
	microDVD  = regexp.MustCompile(`^\s*\{(\d+)\}\{(\d*)\}(.*)$`)
	mpl2      = regexp.MustCompile(`^\s*\[(\d+)\]\[(\d*)\](.*)$`)
	subViewer = regexp.MustCompile(`^\s*(\d+):(\d\d):(\d\d)[.:](\d{1,3})\s*,\s*(\d+):(\d\d):(\d\d)[.:](\d{1,3})\s*$`)
	tmPlayer  = regexp.MustCompile(`^\s*(\d{1,2}):(\d\d):(\d\d)(?:,\d)?[:=](.*)$`)
	curlyTag  = regexp.MustCompile(`\{[^}]*\}`)
	lineBreak = regexp.MustCompile(`(?i)\[br\]`)
)

func parseSRT(lines []string, _ float64) []Cue {
	var cues []Cue
	var body []string
	flush := func() {
		if len(cues) > 0 {
			cues[len(cues)-1].Text = strings.TrimSpace(strings.Join(body, "\n"))
		}
		body = nil
	}
	for _, l := range lines {
		m := srtTiming.FindStringSubmatch(l)
		if m == nil {
			body = append(body, strings.TrimRight(l, " \t"))
			continue
		}
		// The line directly before a timing line is the number of the next cue.
		if n := len(body); n > 0 && digits.MatchString(body[n-1]) {
			body = body[:n-1]
		}
		flush()
		cues = append(cues, Cue{Start: clock(m[1:5]), End: clock(m[5:9])})
	}
	flush()
	return dropEmpty(cues)
}

func parseMicroDVD(lines []string, fps float64) []Cue {
	if fps <= 0 {
		fps = defaultFPS
	}
	var cues []Cue
	first := true
	for _, l := range lines {
		m := microDVD.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		if first {
			first = false
			// "{1}{1}23.976" states the frame rate of the file.
			if v, err := strconv.ParseFloat(strings.TrimSpace(m[3]), 64); err == nil && v > 10 && v < 121 {
				fps = v
				continue
			}
		}
		at := func(s string) time.Duration {
			n, _ := strconv.Atoi(s)
			return time.Duration(float64(n) / fps * float64(time.Second))
		}
		cues = append(cues, Cue{Start: at(m[1]), End: at(m[2]), Text: pipeText(m[3])})
	}
	return dropEmpty(fillEnds(cues))
}

func parseMPL2(lines []string, _ float64) []Cue {
	var cues []Cue
	for _, l := range lines {
		if m := mpl2.FindStringSubmatch(l); m != nil {
			at := func(s string) time.Duration {
				n, _ := strconv.Atoi(s)
				return time.Duration(n) * 100 * time.Millisecond
			}
			cues = append(cues, Cue{Start: at(m[1]), End: at(m[2]), Text: pipeText(m[3])})
		}
	}
	return dropEmpty(fillEnds(cues))
}

func parseSubViewer(lines []string, _ float64) []Cue {
	var cues []Cue
	var body []string
	flush := func() {
		if len(cues) > 0 {
			cues[len(cues)-1].Text = strings.TrimSpace(lineBreak.ReplaceAllString(strings.Join(body, "\n"), "\n"))
		}
		body = nil
	}
	for _, l := range lines {
		if m := subViewer.FindStringSubmatch(l); m != nil {
			flush()
			cues = append(cues, Cue{Start: clock(m[1:5]), End: clock(m[5:9])})
			continue
		}
		body = append(body, strings.TrimSpace(l))
	}
	flush()
	return dropEmpty(cues)
}

func parseTMPlayer(lines []string, _ float64) []Cue {
	var cues []Cue
	for _, l := range lines {
		if m := tmPlayer.FindStringSubmatch(l); m != nil {
			cues = append(cues, Cue{Start: clock([]string{m[1], m[2], m[3], "0"}), Text: pipeText(m[4])})
		}
	}
	return dropEmpty(fillEnds(cues))
}

// clock reads hours, minutes, seconds and a decimal fraction.
func clock(p []string) time.Duration {
	var v [3]int
	for i := range v {
		v[i], _ = strconv.Atoi(p[i])
	}
	frac, _ := strconv.Atoi((p[3] + "00")[:3])
	return time.Duration(v[0])*time.Hour + time.Duration(v[1])*time.Minute +
		time.Duration(v[2])*time.Second + time.Duration(frac)*time.Millisecond
}

// pipeText converts the inline codes of the one-line formats to SRT text.
func pipeText(s string) string {
	italic := strings.Contains(strings.ToLower(s), "{y:i}")
	s = curlyTag.ReplaceAllString(s, "")
	parts := strings.Split(s, "|")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, "/") {
			p = "<i>" + p[1:] + "</i>"
		}
		parts[i] = p
	}
	s = strings.TrimSpace(strings.Join(parts, "\n"))
	if italic && s != "" {
		s = "<i>" + s + "</i>"
	}
	return s
}

// fillEnds gives an end time to cues that do not have one. The time depends on
// the text length, and the cue never runs into the next one.
func fillEnds(cues []Cue) []Cue {
	for i := range cues {
		c := &cues[i]
		if c.End > c.Start {
			continue
		}
		c.End = c.Start + min(time.Second+time.Duration(len(c.Text))*60*time.Millisecond, 6*time.Second)
		for _, n := range cues[i+1:] {
			if n.Start > c.Start {
				c.End = min(c.End, n.Start)
				break
			}
		}
	}
	return cues
}

func dropEmpty(cues []Cue) []Cue {
	out := cues[:0]
	for _, c := range cues {
		if c.Text != "" && c.End > c.Start {
			out = append(out, c)
		}
	}
	return out
}
