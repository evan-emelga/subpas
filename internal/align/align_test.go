package align

import (
	"bufio"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"testing"
)

// The test data comes from His Girl Friday (1940) and Charade (1963), which are
// in the public domain: the speech probability of the film, and the cue times of
// volunteer subtitles from Wikimedia Commons. "es" was made for a copy with
// other cuts, and "fr" is 11 seconds late.
func film(t *testing.T) Signal {
	t.Helper()
	b, err := os.ReadFile("testdata/friday.speech")
	if err != nil {
		t.Fatal(err)
	}
	s := Signal{Step: 0.032, Values: make([]float32, len(b))}
	for i, v := range b {
		s.Values[i] = float32(v) / 255
	}
	return s
}

func times(t *testing.T, name string) []Span {
	t.Helper()
	f, err := os.Open("testdata/" + name + ".times")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []Span
	for sc := bufio.NewScanner(f); sc.Scan(); {
		var a, b float64
		if _, err := fmt.Sscan(sc.Text(), &a, &b); err != nil {
			t.Fatal(err)
		}
		out = append(out, Span{a / 1000, b / 1000})
	}
	return out
}

func apply(cues []Span, f func(i int, t float64) float64) []Span {
	out := make([]Span, len(cues))
	for i, c := range cues {
		out[i] = Span{f(i, c.Start), f(i, c.End)}
	}
	return out
}

func corrected(cues []Span, r Result) []Span {
	return apply(cues, func(i int, t float64) float64 { return t*r.Ratio + r.At(i) })
}

func mustAlign(t *testing.T, ref Signal, cues []Span) Result {
	t.Helper()
	r, err := Align(ref, cues)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("score %.1f, ratio %.4f, parts %v", r.Score, r.Ratio, r.Segments)
	return r
}

// wantClose fails when more than `allowed` of the cues are off by 0.6 seconds.
func wantClose(t *testing.T, got, want []Span, allowed float64) {
	t.Helper()
	bad := 0
	for i := range want {
		if math.Abs(got[i].Start-want[i].Start) > 0.6 {
			bad++
		}
	}
	if share := float64(bad) / float64(len(want)); share > allowed {
		t.Errorf("%.1f%% of the cues are off by more than 0.6 s", share*100)
	}
}

func TestKnownErrors(t *testing.T) {
	ref, truth := film(t), times(t, "friday.en")
	const pal = 25.0 / (24000.0 / 1001)
	cases := map[string]struct {
		damage func(i int, t float64) float64
		ratio  float64
		parts  int
	}{
		"already right":     {func(_ int, t float64) float64 { return t }, 1, 1},
		"3 s late":          {func(_ int, t float64) float64 { return t + 3 }, 1, 1},
		"58 s early":        {func(_ int, t float64) float64 { return t - 58 }, 1, 1},
		"4 minutes late":    {func(_ int, t float64) float64 { return t + 240 }, 1, 1},
		"PAL speed":         {func(_ int, t float64) float64 { return t/pal + 7 }, pal, 1},
		"slow PAL to film":  {func(_ int, t float64) float64 { return t*pal + 2 }, 1 / pal, 1},
		"video has a scene": {func(i int, t float64) float64 { return t + pick(i > 900, -95, 0) }, 1, 2},
		"video lacks a scene": {func(i int, t float64) float64 {
			return t + pick(i > 1200, 40, 0)
		}, 1, 2},
		"two cuts and an offset": {func(i int, t float64) float64 {
			return t + 12 + pick(i > 600, -30, 0) + pick(i > 1300, -9, 0)
		}, 1, 3},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			damaged := apply(truth, c.damage)
			r := mustAlign(t, ref, damaged)
			if math.Abs(r.Ratio-c.ratio) > 1e-9 || len(r.Segments) != c.parts || !r.Sure() {
				t.Errorf("want ratio %.4f and %d parts, sure", c.ratio, c.parts)
			}
			fixed := corrected(damaged, r)
			// The exact line of a cut is not always clear in fast dialogue.
			wantClose(t, fixed, truth, 0.02)
			for _, k := range Verify(ref, fixed, 10) {
				if k.Off() {
					t.Errorf("check at %.0f s: error %.2f", k.Time, k.Error)
				}
			}
		})
	}
}

func pick(cond bool, a, b float64) float64 {
	if cond {
		return a
	}
	return b
}

func TestRealSubtitleWithOffset(t *testing.T) {
	r := mustAlign(t, film(t), times(t, "friday.fr"))
	if !r.Sure() || len(r.Segments) != 1 || math.Abs(r.Segments[0].Offset+11.1) > 0.4 {
		t.Errorf("want one part near -11.1 s")
	}
}

// The English cues are an answer key that does not depend on the audio.
func TestRealSubtitleFromOtherCut(t *testing.T) {
	es := times(t, "friday.es")
	audio := mustAlign(t, film(t), es)
	key := mustAlign(t, FromCues(times(t, "friday.en")), es)
	if !audio.Sure() || !key.Sure() {
		t.Error("want a sure match")
	}
	wantClose(t, corrected(es, audio), corrected(es, key), 0.06)
}

func TestWrongFilmIsNotSure(t *testing.T) {
	if r := mustAlign(t, film(t), times(t, "charade.en")); r.Sure() {
		t.Errorf("score %.1f is too high for a different film", r.Score)
	}
}

func TestVerifyFindsDrift(t *testing.T) {
	ref, truth := film(t), times(t, "friday.en")
	drift := apply(truth, func(_ int, t float64) float64 { return t * 1.0005 })
	checks := Verify(ref, drift, 10)
	if len(checks) != 10 {
		t.Fatalf("got %d checks", len(checks))
	}
	if first, last := checks[0], checks[9]; !first.OK() || last.OK() {
		t.Errorf("want a good start and a bad end, got %+v and %+v", first, last)
	}
}

func TestTooShort(t *testing.T) {
	silent := Signal{Step: 0.032, Values: make([]float32, 100000)}
	if _, err := Align(silent, times(t, "friday.en")); !errors.Is(err, ErrTooShort) {
		t.Errorf("silent film: got %v", err)
	}
	if _, err := Align(film(t), times(t, "friday.en")[:3]); !errors.Is(err, ErrTooShort) {
		t.Errorf("three cues: got %v", err)
	}
}

func TestRandomInputDoesNotPanic(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	ref := film(t)
	for range 5 {
		at, cues := rng.Float64()*600, []Span{}
		for range 8 + rng.IntN(60) {
			end := at + rng.Float64()*8
			cues = append(cues, Span{at, end})
			at = max(0, at+rng.Float64()*40-3)
		}
		r, err := Align(ref, cues)
		if err != nil {
			t.Fatal(err)
		}
		Verify(ref, corrected(cues, r), 10)
	}
}

func TestJunkLineAtTheEnd(t *testing.T) {
	cues := append(times(t, "friday.fr"), Span{35999, 35999.9})
	r := mustAlign(t, film(t), cues)
	if !r.Sure() || len(r.Segments) != 1 || math.Abs(r.At(len(cues)-1)+11.1) > 0.4 {
		t.Error("the junk line changed the result")
	}
}
