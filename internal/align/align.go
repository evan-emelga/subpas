// Package align finds the time correction that makes subtitle cues fit a
// reference signal. The signal says how likely speech is at each moment.
package align

import (
	"errors"
	"math"
	"math/cmplx"
	"slices"
	"sort"
	"sync"

	"github.com/evan-emelga/subpas/internal/fft"
)

// Span is a time range in seconds.
type Span struct{ Start, End float64 }

// Signal holds one value from 0 to 1 for each Step seconds.
type Signal struct {
	Values []float32
	Step   float64
}

// Segment is a run of cues that share one offset.
type Segment struct {
	First  int     // index of the first cue
	Offset float64 // seconds to add after the ratio
}

// Result maps an old time to a new time: new = old*Ratio + Offset.
type Result struct {
	Ratio    float64
	Segments []Segment
	// Score says how far the match is above chance, in standard deviations.
	Score float64
	// Fit is the speech time that the match explains, minus the cost of cuts.
	Fit float64
}

// ErrTooShort means that there is not enough data for a match.
var ErrTooShort = errors.New("not enough subtitle lines or speech to compare")

const (
	gridStep = 0.02 // seconds, for the search over the full film
	dpStep   = 0.05 // seconds, for the search for cuts

	// maxShift limits how far the offset of one part can be from the main
	// offset. Extended editions add up to about 45 minutes.
	maxShift = 50 * 60.0
	// maxRemoved is the longest scene that the video can lack.
	maxRemoved = 3 * 60.0
	// splitCost is the extra speech (in seconds) that a new offset must win.
	// Without it, noise makes false cuts.
	splitCost = 15.0
	// Small steps are common: a film copy often lacks a few frames or seconds.
	// They get a lower cost, because the search range is also much smaller.
	smallShift     = 15.0
	smallSplitCost = 6.0
	// Two parts with almost the same offset are one part.
	minSplit = 0.25
	minCues  = 8
)

// Ratios between the common film frame rates. A subtitle for a 25 fps PAL
// release is 4 percent too fast for a 23.976 fps Blu-ray.
var ratios = func() []float64 {
	const film, cinema, pal = 24000.0 / 1001, 24.0, 25.0
	return []float64{1, pal / film, film / pal, pal / cinema, cinema / pal, cinema / film, film / cinema}
}()

// Align finds the best ratio and offsets. cues must be in order of start time.
func Align(ref Signal, cues []Span) (Result, error) {
	cues = withoutOutliers(cues)
	if len(cues) < minCues || float64(len(ref.Values))*ref.Step < 60 {
		return Result{}, ErrTooShort
	}
	speech := newIntegral(ref)
	if speech.total() < 10 {
		return Result{}, ErrTooShort
	}

	best := globalMatch(speech, cues)
	result := solve(speech, cues, best.ratio, best.offset)
	if best.ratio != 1 {
		// Many small cuts look like a slightly different frame rate. Compare
		// with the simple answer, and keep it when the ratio wins too little.
		if plain := solve(speech, cues, 1, best.offset); plain.Fit+splitCost > result.Fit {
			result = plain
		}
	}
	result.Score = best.score
	return result, nil
}

// solve finds the parts for a fixed ratio.
func solve(speech *integral, cues []Span, ratio, center float64) Result {
	scaled := make([]Span, len(cues))
	for i, c := range cues {
		scaled[i] = Span{c.Start * ratio, c.End * ratio}
	}
	density, _ := cueDensity(scaled)

	result := Result{Ratio: ratio}
	coarse := findCuts(speech, scaled, density, search{center, maxShift, splitCost})
	each(coarse, len(scaled), func(first, end int, offset float64) {
		part := scaled[first:end]
		fine := findCuts(speech, part, density, search{offset, smallShift, smallSplitCost})
		each(fine, len(part), func(a, b int, offset float64) {
			offset = refine(speech, part[a:b], density, offset)
			result.Segments = append(result.Segments, Segment{first + a, offset})
			result.Fit += speech.fitAll(part[a:b], density, offset)
		})
	})
	result.Fit -= smallSplitCost * float64(len(result.Segments)-1)
	return result
}

// each calls f with the first cue, the end and the offset of every segment.
func each(segments []Segment, count int, f func(first, end int, offset float64)) {
	for i, s := range segments {
		end := count
		if i+1 < len(segments) {
			end = segments[i+1].First
		}
		f(s.First, end, s.Offset)
	}
}

// withoutOutliers drops the lines after a pause of more than an hour, such as an
// advertisement at 9:59:59. They would make the rest look thin. At still gives
// them the offset of the last part.
func withoutOutliers(cues []Span) []Span {
	for i := 1; i < len(cues); i++ {
		if cues[i].Start-cues[i-1].Start > 3600 {
			return cues[:i]
		}
	}
	return cues
}

// Sure tells whether the cues belong to the reference. In tests with real films,
// subtitles of a different film scored 4.0 or less, and the hardest correct
// subtitle (five parts from another cut) scored 5.0.
func (r Result) Sure() bool { return r.Score >= 4.5 }

// Check is the remaining error in one part of the film.
type Check struct {
	Time  float64 // seconds, in the video
	Error float64 // seconds; positive means that the cues are too early
	Clear bool    // false when noise can cause the same value
}

// OK tells whether a viewer sees this part in sync.
func (c Check) OK() bool { return math.Abs(c.Error) <= 0.5 }

// Off tells whether this part is certainly out of sync.
func (c Check) Off() bool { return c.Clear && !c.OK() }

// Verify measures the remaining error at several points, from the start of the
// film to the end. cues must already have their new times. Each point uses only
// the cues near it, so a slow drift or a missed cut shows up here.
func Verify(ref Signal, cues []Span, points int) []Check {
	var out []Check
	for n := range points {
		part := cues[n*len(cues)/points : (n+1)*len(cues)/points]
		if len(part) >= minCues {
			out = append(out, Measure(ref, 0, part))
		}
	}
	return out
}

// Reach is how far Measure looks to each side, in seconds.
const Reach = 5.0

// Measure compares some cues with a signal that starts at refStart seconds.
func Measure(ref Signal, refStart float64, cues []Span) Check {
	const step, clear = 0.02, 2.5
	speech := newIntegral(ref)
	density, _ := cueDensity(cues)
	best, bestFit, sum, squares, count := 0.0, math.Inf(-1), 0.0, 0.0, 0.0
	for o := -Reach; o <= Reach; o += step {
		fit := speech.fitAll(cues, density, o-refStart)
		if fit > bestFit {
			best, bestFit = o, fit
		}
		sum, squares, count = sum+fit, squares+fit*fit, count+1
	}
	average := sum / count
	deviation := math.Sqrt(max(squares/count-average*average, 1e-9))
	return Check{
		Time:  cues[len(cues)/2].Start,
		Error: best,
		Clear: (bestFit-average)/deviation >= clear,
	}
}

// At returns the offset for cue i.
func (r Result) At(i int) float64 {
	n := sort.Search(len(r.Segments), func(n int) bool { return r.Segments[n].First > i })
	return r.Segments[max(n-1, 0)].Offset
}

// integral answers "how much speech is between a and b" in constant time.
type integral struct {
	sum  []float64
	step float64
}

func newIntegral(s Signal) *integral {
	in := &integral{sum: make([]float64, len(s.Values)+1), step: s.Step}
	for i, v := range s.Values {
		in.sum[i+1] = in.sum[i] + float64(v)*s.Step
	}
	return in
}

func (in *integral) total() float64    { return in.sum[len(in.sum)-1] }
func (in *integral) duration() float64 { return float64(len(in.sum)-1) * in.step }

func (in *integral) at(t float64) float64 {
	x := t / in.step
	if x <= 0 {
		return 0
	}
	i := int(x)
	if i >= len(in.sum)-1 {
		return in.total()
	}
	return in.sum[i] + (x-float64(i))*(in.sum[i+1]-in.sum[i])
}

// fit rewards speech inside a cue and punishes speech in the gap before next.
// The weights make the expected value zero for a random offset. Without the
// gap part, every scene with a lot of dialogue looks like a good match.
func (in *integral) fit(c Span, next, density, offset float64) float64 {
	a, b := in.at(c.Start+offset), in.at(c.End+offset)
	return (b - a) - density*(in.at(max(next, c.End)+offset)-a)
}

func (in *integral) fitAll(cues []Span, density, offset float64) float64 {
	sum := 0.0
	for i, c := range cues {
		sum += in.fit(c, nextStart(cues, i), density, offset)
	}
	return sum
}

func nextStart(cues []Span, i int) float64 {
	if i+1 < len(cues) {
		return cues[i+1].Start
	}
	return cues[i].End
}

// cueDensity returns the share of time that has a cue, and the last end time.
func cueDensity(cues []Span) (density, last float64) {
	covered := 0.0
	last = cues[0].Start
	for _, c := range cues {
		covered += max(0, c.End-max(c.Start, last))
		last = max(last, c.End)
	}
	return covered / max(last-cues[0].Start, 1), last
}

type match struct {
	ratio, offset, peak float64
	score               float64 // standard deviations above the mean
}

// globalMatch tests every offset for every ratio with a cross-correlation.
func globalMatch(speech *integral, cues []Span) match {
	density, last := cueDensity(cues)
	refLen := int(speech.duration()/gridStep) + 1
	cueLen := int(last*1.05/gridStep) + 1
	size := 2
	for size < refLen+cueLen {
		size *= 2
	}
	plan := fft.New[complex128](size)

	ref := make([]complex128, size)
	mean := speech.total() / speech.duration()
	for i := range refLen {
		t := float64(i) * gridStep
		ref[i] = complex((speech.at(t+gridStep)-speech.at(t))/gridStep-mean, 0)
	}
	plan.Forward(ref)

	results := make([]match, len(ratios))
	var wg sync.WaitGroup
	for n, ratio := range ratios {
		wg.Go(func() {
			x := make([]complex128, size)
			for i := int(cues[0].Start * ratio / gridStep); i < int(last*ratio/gridStep); i++ {
				x[i] = complex(-density*gridStep, 0)
			}
			for _, c := range cues {
				for i := int(c.Start * ratio / gridStep); i < int(c.End*ratio/gridStep) && i < cueLen; i++ {
					x[i] = complex((1-density)*gridStep, 0)
				}
			}
			plan.Forward(x)
			// The inverse transform is a forward transform of the conjugate.
			for i := range x {
				x[i] = cmplx.Conj(ref[i]) * x[i]
			}
			plan.Forward(x)

			m := match{ratio: ratio, peak: math.Inf(-1)}
			var sum, squares float64
			count := 0
			// Offsets where at least half of the cues can be inside the film.
			for lag := -cueLen / 2; lag < refLen/2; lag++ {
				v := real(x[(lag+size)%size]) / float64(size)
				if v > m.peak {
					m.peak, m.offset = v, float64(lag)*gridStep
				}
				sum += v
				squares += v * v
				count++
			}
			average := sum / float64(count)
			m.score = (m.peak - average) / math.Sqrt(max(squares/float64(count)-average*average, 1e-9))
			results[n] = m
		})
	}
	wg.Wait()

	best := results[0]
	for _, m := range results[1:] {
		if m.peak > best.peak*1.02 { // prefer "no change" when it is a tie
			best = m
		}
	}
	return best
}

// search is the range of offsets for findCuts, and the cost of a new part.
type search struct{ center, reach, cost float64 }

// findCuts gives each cue the offset with the best fit, and pays the cost
// each time the offset changes. This is a shortest-path search over (cue, offset),
// so the result is the best possible list of parts.
//
// A larger offset means that the video has an extra scene. A smaller offset
// means that the video lacks a scene, and maxRemoved limits its length.
// Without this limit, the search can jump far ahead and then back in time.
func findCuts(speech *integral, cues []Span, density float64, in search) []Segment {
	const removed = int(maxRemoved / dpStep)
	width := int(2*in.reach/dpStep) + 1
	offset := func(o int) float64 { return in.center + float64(o-width/2)*dpStep }

	score := make([]float64, width)
	previous := make([]float64, width)
	jumped := make([][]uint64, len(cues)) // bit o: cue i changed to offset o here
	peaks := make([][]int32, len(cues))   // offsets where the running maximum of cue i-1 grew
	for i, c := range cues {
		score, previous = previous, score
		jumped[i] = make([]uint64, width/64+1)
		next := nextStart(cues, i)
		peak, ahead := math.Inf(-1), 0
		for o := range score {
			for ; ahead <= min(o+removed, width-1); ahead++ {
				if previous[ahead] > peak {
					peak = previous[ahead]
					peaks[i] = append(peaks[i], int32(ahead))
				}
			}
			score[o] = previous[o]
			if s := peak - in.cost; s > score[o] {
				score[o] = s
				jumped[i][o/64] |= 1 << (o % 64)
			}
			score[o] += speech.fit(c, next, density, offset(o))
		}
	}

	at := 0
	for o, s := range score {
		if s > score[at] {
			at = o
		}
	}
	var out []Segment
	for i := len(cues) - 1; i >= 0; i-- {
		if i == 0 || jumped[i][at/64]&(1<<(at%64)) != 0 {
			out = append(out, Segment{First: i, Offset: offset(at)})
			reach := int32(at + removed)
			n := sort.Search(len(peaks[i]), func(n int) bool { return peaks[i][n] > reach })
			at = int(peaks[i][n-1])
		}
	}
	slices.Reverse(out)

	return tidy(out)
}

// tidy joins parts that are not real cuts.
func tidy(in []Segment) []Segment {
	out := in[:1]
	for i, s := range in[1:] {
		last := out[len(out)-1].Offset
		// A part that jumps away and comes back to the same offset is false. It
		// happens when the reference has no lines for a scene.
		island := i+2 < len(in) && math.Abs(in[i+2].Offset-last) < 1 && math.Abs(s.Offset-last) > 2
		if !island && math.Abs(s.Offset-last) >= minSplit {
			out = append(out, s)
		}
	}
	return out
}

// refine searches near a coarse offset in steps of 10 ms.
func refine(speech *integral, cues []Span, density, offset float64) float64 {
	best, bestScore := offset, math.Inf(-1)
	for n := -20; n <= 20; n++ {
		o := offset + float64(n)*0.01
		if s := speech.fitAll(cues, density, o); s > bestScore {
			best, bestScore = o, s
		}
	}
	return best
}

// FromCues makes a reference from cues that are already in sync, such as a
// subtitle track inside the video.
func FromCues(cues []Span) Signal {
	const step = 0.01
	_, last := cueDensity(cues)
	s := Signal{Step: step, Values: make([]float32, int(last/step)+2)}
	for _, c := range cues {
		for i := max(0, int(c.Start/step)); i < int(c.End/step); i++ {
			s.Values[i] = 1
		}
	}
	return s
}
