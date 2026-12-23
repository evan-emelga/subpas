package find

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Name is what a file name says about a movie.
type Name struct {
	Title string
	Year  int // 0 if unknown
	words []string
	group string
}

// String is the text for the search field.
func (n Name) String() string {
	if n.Year == 0 {
		return n.Title
	}
	return n.Title + " " + strconv.Itoa(n.Year)
}

var (
	fileType  = regexp.MustCompile(`(?i)\.(mkv|mp4|m4v|mov|avi|ts|m2ts|webm|srt|ass|ssa|sub|txt|vtt|zip)$`)
	prefix    = regexp.MustCompile(`(?i)^\s*(\[[^\]]*\]|www\.\S+)[\s._-]*`)
	groupName = regexp.MustCompile(`-([A-Za-z0-9]{2,})(\[[^\]]*\])?$`)
	notWord   = regexp.MustCompile(`[^\p{L}\p{N}'&!,:-]+`)
	notLetter = regexp.MustCompile(`[^\p{L}\p{N}]+`)

	// These words never belong to a title, so the title ends before them.
	afterTitle = regexp.MustCompile(`(?i)^(\d{3,4}[pi]|4k|uhd|blu-?ray|bd-?rip|br-?rip|bd-?remux|remux|web-?rip|web-?dl|hd-?rip|dvd-?rip|dvd-?scr|hdtv|hd-?ts|hd-?cam|[xh]\.?26[45]|hevc|avc|xvid|hdr(10)?|10bit)$`)
	// Names that say nothing about the movie, for example 00800.m2ts.
	noTitle = regexp.MustCompile(`(?i)^(\d+|movie|film|video|title[ _]?\w*|untitled|sample|track.*)?$`)
)

// Parse reads the title and the year from a file name or a release name, such
// as "Blade.Runner.2049.2017.2160p.BluRay.x265-GROUP.mkv".
func Parse(name string) Name {
	name = fileType.ReplaceAllString(name, "")
	n := parse(prefix.ReplaceAllString(name, ""))
	if n.Title == "" || n.Year == 0 && noTitle.MatchString(n.Title) {
		n = parse(name) // the prefix was the title, as in "[REC]"
	}
	return n
}

func parse(name string) Name {
	n := Name{words: strings.Fields(notLetter.ReplaceAllString(strings.ToLower(name), " "))}
	if m := groupName.FindStringSubmatch(name); m != nil {
		n.group = strings.ToLower(m[1])
	}
	words := strings.Fields(notWord.ReplaceAllString(name, " "))
	end, last := len(words), time.Now().Year()+1
	for i := 1; i < len(words); i++ {
		if afterTitle.MatchString(words[i]) {
			end = i
			break
		}
	}
	// The last year counts, because a title can contain one: "1917 2019".
	for i := end - 1; i > 0; i-- {
		if y, err := strconv.Atoi(words[i]); err == nil && len(words[i]) == 4 && y >= 1900 && y <= last {
			n.Year, end = y, i
			break
		}
	}
	title := slices.DeleteFunc(slices.Clone(words[:end]), func(w string) bool { return strings.Trim(w, "-") == "" })
	if i := slices.IndexFunc(title, func(w string) bool { return strings.EqualFold(w, "aka") }); i > 0 {
		title = title[:i]
	}
	n.Title = strings.Trim(strings.Join(title, " "), " -,")
	return n
}

// Guess reads the name of a video file. It uses the folder name if that says
// more about the same movie.
func Guess(path string) Name {
	file, dir := Parse(filepath.Base(path)), Parse(filepath.Base(filepath.Dir(path)))
	empty := noTitle.MatchString(file.Title) && file.Year == 0
	if dir.Title != "" && (empty || file.Year == 0 && dir.Year != 0 && related(file.Title, dir.Title)) {
		file.Title, file.Year = dir.Title, dir.Year
	}
	file.words = append(file.words, dir.words...)
	return file
}

func related(a, b string) bool {
	in := strings.Fields(strings.ToLower(b))
	return slices.ContainsFunc(strings.Fields(strings.ToLower(a)), func(w string) bool {
		return len(w) > 3 && slices.Contains(in, w)
	})
}

// A trait is a property that two releases of a movie can share. Releases with
// the same source and edition usually have the same timing.
type trait struct {
	label string
	words string // any of these, with spaces around each one
}

var (
	sources = []trait{
		{"CAM", " cam hdcam camrip hdts telesync hdtc telecine "},
		{"BluRay", " bluray bdrip brrip bdremux remux bdmux uhd "},
		{"WEB", " web webdl webrip nf amzn dsnp netflix hbogo "},
		{"DVD", " dvd dvdrip dvdscr "},
		{"HDTV", " hdtv "},
	}
	sizes    = []trait{{"2160p", " 2160p 4k uhd "}, {"1080p", " 1080p 1080i "}, {"720p", " 720p "}}
	editions = []trait{
		{"Extended", " extended "}, {"Director's Cut", " directors "}, {"Unrated", " unrated uncut "},
		{"Theatrical", " theatrical "}, {"IMAX", " imax "},
	}
	ranges = []trait{{"HDR", " hdr hdr10 dv "}}
	// These files do not hold the full dialogue.
	partial = []trait{{"Partial", " trailer sign signs forced teaser "}}
)

// find returns the labels of all traits that the name has.
func (n Name) find(traits []trait) []string {
	words := " " + strings.Join(n.words, " ") + " "
	for _, r := range [][2]string{{" blu ray ", " bluray "}, {" web dl ", " webdl "}, {" web rip ", " webrip "}, {" director s ", " directors "}} {
		words = strings.ReplaceAll(words, r[0], r[1])
	}
	var out []string
	for _, t := range traits {
		if slices.ContainsFunc(strings.Fields(words), func(w string) bool { return strings.Contains(t.words, " "+w+" ") }) {
			out = append(out, t.label)
		}
	}
	return out
}

// compare returns how close a release is to the video, and what they share.
func compare(video, release Name) (score int, same []string) {
	check := func(traits []trait, equal, different int) {
		a, b := video.find(traits), release.find(traits)
		if len(a) == 0 || len(b) == 0 {
			return
		}
		score -= different
		for _, label := range a {
			if slices.Contains(b, label) {
				score += different + equal
				same = append(same, label)
				return
			}
		}
	}
	check(sources, 4, 2)
	check(sizes, 1, 0)
	check(ranges, 1, 0)
	check(editions, 3, 3)
	has := func(n Name, traits []trait) bool { return len(n.find(traits)) > 0 }
	if has(video, editions) != has(release, editions) {
		score -= 2
	}
	if video.group != "" && video.group == release.group {
		score += 4
		same = append(same, strings.ToUpper(video.group))
	}
	if has(release, sources[:1]) && !has(video, sources[:1]) {
		score -= 4
	}
	if has(release, partial) {
		score -= 10
	}
	return score, same
}
