package speech

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"runtime"
	"sync"
)

const (
	blockChunks  = 1875 // 60 seconds
	warmupChunks = 64   // 2 seconds, so that the network settles before a block
)

// Detect reads 16 kHz mono signed 16-bit little-endian samples until EOF. It
// returns one speech probability for each 32 ms. onRead gets the number of
// seconds that it read so far.
func Detect(ctx context.Context, r io.Reader, onRead func(seconds float64)) ([]float32, error) {
	m, err := loadModel()
	if err != nil {
		return nil, err
	}

	const history = warmupChunks*ChunkSize + contextSize
	type job struct {
		samples []float32 // history followed by the block
		out     []float32
		warmup  int // chunks of history to run first
	}
	jobs := make(chan job)
	var wg sync.WaitGroup
	for range max(1, runtime.NumCPU()-1) {
		wg.Go(func() {
			s := newState()
			for j := range jobs {
				s.reset()
				for i := -j.warmup; i < len(j.out); i++ {
					at := (i + warmupChunks) * ChunkSize
					p := m.run(s, j.samples[at:][:contextSize+ChunkSize])
					if i >= 0 {
						j.out[i] = p
					}
				}
			}
		})
	}

	var parts [][]float32
	raw := make([]byte, blockChunks*ChunkSize*2)
	tail := make([]float32, history)
	total := 0
	var readErr error
	for readErr == nil && ctx.Err() == nil {
		var n int
		n, readErr = io.ReadFull(r, raw)
		if n /= 2; n == 0 {
			break
		}
		chunks := (n + ChunkSize - 1) / ChunkSize
		samples := make([]float32, history+chunks*ChunkSize)
		copy(samples, tail)
		for i := range n {
			samples[history+i] = float32(int16(binary.LittleEndian.Uint16(raw[2*i:]))) / 32768
		}
		tail = samples[len(samples)-history:]
		out := make([]float32, chunks)
		parts = append(parts, out)
		warmup := warmupChunks
		if total == 0 {
			warmup = 0 // there is no audio before the first block
		}
		jobs <- job{samples, out, warmup}
		total += n
		if onRead != nil {
			onRead(float64(total) / SampleRate)
		}
	}
	close(jobs)
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return nil, readErr
	}
	var all []float32
	for _, p := range parts {
		all = append(all, p...)
	}
	return all, nil
}
