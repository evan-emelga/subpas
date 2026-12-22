// Package fft is a small radix-2 Fourier transform.
package fft

import (
	"math"
	"math/bits"
)

// Plan holds the constants for one transform size. It is safe to share.
type Plan[C complex64 | complex128] struct {
	n       int
	twiddle []C
	reverse []int32
}

// New makes a plan. n must be a power of two.
func New[C complex64 | complex128](n int) *Plan[C] {
	if n < 2 || n&(n-1) != 0 {
		panic("fft: size must be a power of two")
	}
	p := &Plan[C]{n: n, twiddle: make([]C, n/2), reverse: make([]int32, n)}
	for i := range p.twiddle {
		s, c := math.Sincos(-2 * math.Pi * float64(i) / float64(n))
		p.twiddle[i] = C(complex(c, s))
	}
	shift := 64 - bits.Len(uint(n-1))
	for i := range p.reverse {
		p.reverse[i] = int32(bits.Reverse64(uint64(i)) >> shift)
	}
	return p
}

// Forward transforms x in place. len(x) must be the plan size.
func (p *Plan[C]) Forward(x []C) {
	for i, r := range p.reverse {
		if int(r) > i {
			x[i], x[r] = x[r], x[i]
		}
	}
	for size := 2; size <= p.n; size *= 2 {
		half, step := size/2, p.n/size
		for start := 0; start < p.n; start += size {
			lo := x[start : start+half]
			hi := x[start+half : start+size]
			for k := range lo {
				t := hi[k] * p.twiddle[k*step]
				hi[k] = lo[k] - t
				lo[k] += t
			}
		}
	}
}
