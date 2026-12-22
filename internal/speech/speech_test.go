package speech

import (
	"bytes"
	"context"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The golden file holds the output of the official ONNX model for a 12 second
// clip of Charade (1963, public domain).
func TestMatchesOfficialModel(t *testing.T) {
	pcm, err := os.ReadFile("testdata/speech.pcm")
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile("testdata/speech.golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Detect(context.Background(), bytes.NewReader(pcm), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Fields(string(golden))
	if len(want) < 300 || len(got) != len(want) {
		t.Fatalf("got %d values, want %d", len(got), len(want))
	}
	worst := 0.0
	for i, w := range want {
		v, err := strconv.ParseFloat(w, 64)
		if err != nil {
			t.Fatal(err)
		}
		worst = max(worst, math.Abs(v-float64(got[i])))
	}
	t.Logf("largest difference: %.6f", worst)
	if worst > 0.001 {
		t.Fatalf("largest difference %.6f is more than 0.001", worst)
	}
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Detect(ctx, bytes.NewReader(make([]byte, 1<<20)), nil); err == nil {
		t.Fatal("want an error after cancel")
	}
}

func BenchmarkMinuteOfAudio(b *testing.B) {
	m, err := loadModel()
	if err != nil {
		b.Fatal(err)
	}
	s, x := newState(), make([]float32, contextSize+ChunkSize)
	for i := range x {
		x[i] = float32(math.Sin(float64(i) / 5))
	}
	for b.Loop() {
		for range blockChunks {
			m.run(s, x)
		}
	}
}
