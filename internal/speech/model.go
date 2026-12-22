// Package speech finds the parts of an audio track where people speak.
//
// It runs the Silero VAD v6 network (MIT license, see LICENSE.silero-vad) in
// plain Go. The app then needs no machine learning library or extra DLL.
package speech

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"sync"

	"github.com/evan-emelga/subpas/internal/fft"
)

const (
	SampleRate = 16000
	// ChunkSize is the number of samples for one probability (32 ms).
	ChunkSize = 512

	contextSize = 64 // samples of the previous chunk that the network also sees
	fftSize     = 256
	hop         = 128
	frames      = 4
	bins        = fftSize/2 + 1
	hidden      = 128
)

//go:embed silero_vad_16k.safetensors
var weightsFile []byte

type conv struct {
	in, out, stride int
	weight          []float32 // [out][kernel=3][in]
	bias            []float32
}

type model struct {
	plan      *fft.Plan[complex64]
	window    [fftSize]float32
	encoder   [4]conv
	wx, wh    []float32 // LSTM weights, [4*hidden][hidden]
	lstmBias  []float32
	final     []float32
	finalBias float32
}

var loadModel = sync.OnceValues(func() (*model, error) { return parseModel(weightsFile) })

func parseModel(file []byte) (*model, error) {
	type tensorInfo struct {
		Shape   []int  `json:"shape"`
		Offsets [2]int `json:"data_offsets"`
	}
	size := int(binary.LittleEndian.Uint64(file))
	var header map[string]tensorInfo
	if err := json.Unmarshal(file[8:8+size], &header); err != nil {
		return nil, fmt.Errorf("speech model: %w", err)
	}
	data := file[8+size:]
	tensor := func(name string) []float32 {
		t := header[name]
		out := make([]float32, (t.Offsets[1]-t.Offsets[0])/4)
		for i := range out {
			out[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[t.Offsets[0]+4*i:]))
		}
		return out
	}

	m := &model{
		plan: fft.New[complex64](fftSize),
		wx:   tensor("lstm_cell.weight_ih"),
		wh:   tensor("lstm_cell.weight_hh"),
	}
	// The first layer of the network is a Fourier transform with a Hann window.
	for i := range m.window {
		m.window[i] = float32(0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/fftSize))
	}
	for i, stride := range []int{1, 2, 2, 1} {
		name := fmt.Sprintf("conv%d", i+1)
		shape := header[name+".weight"].Shape // [out][in][3]
		src := tensor(name + ".weight")
		c := conv{out: shape[0], in: shape[1], stride: stride, bias: tensor(name + ".bias"), weight: make([]float32, len(src))}
		for o := range c.out {
			for n := range c.in {
				for k := range 3 {
					c.weight[(o*3+k)*c.in+n] = src[(o*c.in+n)*3+k]
				}
			}
		}
		m.encoder[i] = c
	}
	bi, bh := tensor("lstm_cell.bias_ih"), tensor("lstm_cell.bias_hh")
	m.lstmBias = make([]float32, len(bi))
	for i := range bi {
		m.lstmBias[i] = bi[i] + bh[i]
	}
	m.final = tensor("final_conv.weight")
	m.finalBias = tensor("final_conv.bias")[0]
	return m, nil
}

// state is the memory of the network, plus work buffers. Use one per goroutine.
type state struct {
	h, c     [hidden]float32
	padded   [contextSize + ChunkSize + 64]float32
	spectrum [fftSize]complex64
	layers   [5][]float32
}

func newState() *state {
	s := &state{}
	for i, n := range []int{frames * bins, frames * 128, 2 * 64, 64, 128} {
		s.layers[i] = make([]float32, n)
	}
	return s
}

func (s *state) reset() { s.h, s.c = [hidden]float32{}, [hidden]float32{} }

// run returns the speech probability for one chunk. x is the context followed
// by the chunk.
func (m *model) run(s *state, x []float32) float32 {
	const n = contextSize + ChunkSize
	copy(s.padded[:], x[:n])
	for i := range 64 { // reflect padding on the right side
		s.padded[n+i] = x[n-2-i]
	}
	for f := range frames {
		seg := s.padded[f*hop:][:fftSize]
		for i, w := range m.window {
			s.spectrum[i] = complex(seg[i]*w, 0)
		}
		m.plan.Forward(s.spectrum[:])
		out := s.layers[0][f*bins:][:bins]
		for i := range out {
			re, im := real(s.spectrum[i]), imag(s.spectrum[i])
			out[i] = float32(math.Sqrt(float64(re*re + im*im)))
		}
	}
	for i := range m.encoder {
		m.encoder[i].apply(s.layers[i], s.layers[i+1])
	}
	return m.lstm(s, s.layers[4])
}

func (c *conv) apply(in, out []float32) {
	steps := len(in) / c.in
	for t := range len(out) / c.out {
		for o := range c.out {
			sum := c.bias[o]
			for k := range 3 {
				if at := t*c.stride + k - 1; at >= 0 && at < steps {
					sum += dot(c.weight[(o*3+k)*c.in:][:c.in], in[at*c.in:][:c.in])
				}
			}
			out[t*c.out+o] = max(sum, 0)
		}
	}
}

func (m *model) lstm(s *state, x []float32) float32 {
	var gates [4 * hidden]float32
	for i := range gates {
		gates[i] = m.lstmBias[i] + dot(m.wx[i*hidden:][:hidden], x) + dot(m.wh[i*hidden:][:hidden], s.h[:])
	}
	logit := m.finalBias
	for i := range hidden {
		input := sigmoid(gates[i])
		forget := sigmoid(gates[hidden+i])
		update := float32(math.Tanh(float64(gates[2*hidden+i])))
		output := sigmoid(gates[3*hidden+i])
		s.c[i] = forget*s.c[i] + input*update
		s.h[i] = output * float32(math.Tanh(float64(s.c[i])))
		logit += m.final[i] * max(s.h[i], 0)
	}
	return sigmoid(logit)
}

func sigmoid(x float32) float32 { return float32(1 / (1 + math.Exp(-float64(x)))) }

func dot(a, b []float32) float32 {
	b = b[:len(a)]
	var s0, s1, s2, s3 float32
	i := 0
	for ; i+4 <= len(a); i += 4 {
		x, y := a[i:i+4:i+4], b[i:i+4:i+4]
		s0 += x[0] * y[0]
		s1 += x[1] * y[1]
		s2 += x[2] * y[2]
		s3 += x[3] * y[3]
	}
	for ; i < len(a); i++ {
		s0 += a[i] * b[i]
	}
	return s0 + s1 + s2 + s3
}
