// Package find looks for Indonesian subtitles on the internet.
//
// It uses two public services that need no account: Cinemeta knows movies by
// title, and the OpenSubtitles add-on of Stremio lists the subtitles. Both
// follow https://github.com/Stremio/stremio-addon-sdk/blob/master/docs/protocol.md
package find

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Client asks the services.
type Client struct {
	Movies    string // address of the movie service
	Subtitles string // address of the subtitle service
	Files     string // subtitle files must come from this domain
	Agent     string // name and version of the app
	HTTP      *http.Client
}

// New returns a client for the public services.
func New(agent string) *Client {
	return &Client{
		Movies:    "https://v3-cinemeta.strem.io",
		Subtitles: "https://opensubtitles-v3.strem.io",
		Files:     "strem.io",
		Agent:     agent,
		HTTP:      &http.Client{Timeout: 30 * time.Second},
	}
}

// Movie is one movie that fits the title.
type Movie struct {
	ID   string `json:"id"` // IMDb number, such as tt1375666
	Name string `json:"name"`
	Year string `json:"year"`
}

// Subtitle is one Indonesian subtitle in the list.
type Subtitle struct {
	ID      string   `json:"id"`
	Release string   `json:"release"` // the movie release that it was made for
	Same    []string `json:"same"`    // what this release and the video share
	url     string
}

// Search returns the movies that fit the name, with the best one first.
func (c *Client) Search(ctx context.Context, n Name) ([]Movie, error) {
	if n.Title == "" {
		return nil, nil
	}
	movies, err := c.search(ctx, n.Title)
	if err != nil {
		return nil, err
	}
	distance := func(m Movie) int {
		y, err := strconv.Atoi(m.Year[:min(4, len(m.Year))])
		if n.Year == 0 || err != nil {
			return 100
		}
		return max(y-n.Year, n.Year-y)
	}
	near := func(m Movie) bool { return distance(m) <= 1 }
	if n.Year != 0 && !slices.ContainsFunc(movies, near) {
		// The "year" can be a part of the title, as in "Wonder Woman 1984".
		more, err := c.search(ctx, n.String())
		if err != nil {
			return nil, err
		}
		movies = append(more, movies...)
	}
	// An equal title and the right year count. For the rest, keep the order of the
	// service. A year can differ a little between two sites.
	cost := func(m Movie) int {
		c := 4
		switch name := Parse(m.Name); {
		case slices.Equal(name.words, Parse(n.String()).words):
			c = 0
		case slices.Equal(name.words, Parse(n.Title).words):
			c = 1
		}
		return c + min(distance(m), 4)
	}
	slices.SortStableFunc(movies, func(a, b Movie) int { return cmp.Compare(cost(a), cost(b)) })
	seen := map[string]bool{}
	movies = slices.DeleteFunc(movies, func(m Movie) bool {
		again := seen[m.ID]
		seen[m.ID] = true
		return again
	})
	return movies[:min(len(movies), 8)], nil
}

func (c *Client) search(ctx context.Context, title string) ([]Movie, error) {
	var answer struct {
		Metas []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Year string `json:"releaseInfo"`
		} `json:"metas"`
	}
	err := c.getJSON(ctx, c.Movies+"/catalog/movie/top/search="+url.PathEscape(title)+".json", &answer)
	var out []Movie
	for _, m := range answer.Metas {
		if validID(m.ID) && m.Name != "" {
			out = append(out, Movie(m))
		}
	}
	return out, err
}

// validID checks an IMDb number, because it becomes a part of an address.
func validID(id string) bool {
	digits, ok := strings.CutPrefix(id, "tt")
	_, err := strconv.ParseUint(digits, 10, 64)
	return ok && err == nil
}

// List returns the Indonesian subtitles of a movie. The subtitles that fit the
// video file best come first.
func (c *Client) List(ctx context.Context, movie string, video Name) ([]Subtitle, error) {
	if !validID(movie) {
		return nil, fmt.Errorf("not a movie number: %q", movie)
	}
	var answer struct {
		Subtitles []struct {
			ID      string `json:"id"`
			URL     string `json:"url"`
			Lang    string `json:"lang"`
			Release string `json:"movieReleaseName"`
			File    string `json:"subtitleFileName"`
		} `json:"subtitles"`
	}
	if err := c.getJSON(ctx, c.Subtitles+"/subtitles/movie/"+movie+".json", &answer); err != nil {
		return nil, err
	}
	type item struct {
		Subtitle
		score int
	}
	var items []item
	for _, s := range answer.Subtitles {
		if s.Lang != "ind" || !c.allowed(s.URL) {
			continue
		}
		release := strings.TrimSpace(cmp.Or(strings.TrimSpace(s.Release), s.File, s.ID))
		// The file name of the subtitle sometimes says more than the release.
		name, file := Parse(release), Parse(s.File)
		name.words = append(name.words, file.words...)
		if file.group == video.group {
			name.group = file.group
		}
		score, same := compare(video, name)
		items = append(items, item{Subtitle{ID: s.ID, Release: release, Same: same, url: s.URL}, score})
	}
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(b.score, a.score) })
	out := make([]Subtitle, len(items))
	for i := range items {
		out[i] = items[i].Subtitle
	}
	return out, nil
}

// allowed checks the address of a subtitle file, because it comes from the
// internet.
func (c *Client) allowed(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	host := u.Hostname()
	return u.Scheme == "https" && (host == c.Files || strings.HasSuffix(host, "."+c.Files))
}

// maxSize is far above any text subtitle.
const maxSize = 10 << 20

// ErrTooLarge means that a file is not a text subtitle.
var ErrTooLarge = errors.New("the file is too large for a subtitle")

// Download returns the content of a subtitle from List.
func (c *Client) Download(ctx context.Context, s Subtitle) ([]byte, error) {
	data, err := c.get(ctx, s.url)
	return repair(data), err
}

// repair corrects a text that the service converted to UTF-8 twice, so that "à"
// became "Ã\u00a0". About 1 of 6 Indonesian subtitles had this in December 2026.
// It changes a text only if the full text can go back.
func repair(data []byte) []byte {
	once := make([]byte, 0, len(data))
	for _, r := range string(bytes.TrimPrefix(data, []byte("\ufeff"))) {
		b, ok := charmap.Windows1252.EncodeRune(r)
		if !ok && r >= 0x80 && r < 0xa0 { // five codes have no character
			b, ok = byte(r), true
		}
		if !ok {
			return data
		}
		once = append(once, b)
	}
	if !utf8.Valid(once) {
		return data
	}
	return once
}

func (c *Client) getJSON(ctx context.Context, address string, out any) error {
	data, err := c.get(ctx, address)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (c *Client) get(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.Agent)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", req.URL.Host, res.Status)
	}
	return readAll(res.Body)
}

func readAll(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxSize+1))
	if err == nil && len(data) > maxSize {
		err = ErrTooLarge
	}
	return data, err
}
