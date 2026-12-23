package find

import (
	"archive/zip"
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Unzip saves the subtitles of a ZIP file in dir and returns their paths. The
// subtitle that fits the video best comes first. types are the file types to
// look for, such as ".srt".
func Unzip(path, dir string, types []string, video Name) ([]string, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	type item struct {
		path  string
		score int
	}
	var items []item
	for _, f := range z.File {
		name := f.Name[strings.LastIndexAny(f.Name, `/\`)+1:]
		if !slices.Contains(types, strings.ToLower(filepath.Ext(name))) || strings.HasPrefix(name, ".") || len(items) == 50 {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := readAll(r)
		r.Close()
		if err != nil {
			return nil, err
		}
		out, err := Store(dir, name, data)
		if err != nil {
			return nil, err
		}
		release := Parse(name)
		score, _ := compare(video, release)
		if slices.Equal(Parse(video.Title).words, Parse(release.Title).words) {
			score += 100 // a ZIP file can have subtitles for more than one movie
		}
		items = append(items, item{out, score})
	}
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(b.score, a.score) })
	out := make([]string, len(items))
	for i := range items {
		out[i] = items[i].path
	}
	return out, nil
}

var badInName = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)

// Store writes a file into its own new folder in dir, so that two files with the
// same name can exist. It changes characters that Windows does not allow.
func Store(dir, name string, data []byte) (string, error) {
	own, err := os.MkdirTemp(dir, "")
	if err != nil {
		return "", err
	}
	ext := filepath.Ext(name)
	base := []rune(strings.Trim(badInName.ReplaceAllString(strings.TrimSuffix(name, ext), " "), " ."))
	base = base[:min(len(base), 100)]
	if len(base) == 0 {
		base = []rune("subtitle")
	}
	path := filepath.Join(own, string(base)+badInName.ReplaceAllString(ext, ""))
	return path, os.WriteFile(path, data, 0o600)
}
