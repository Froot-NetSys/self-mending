package main

import (
	"bytes"
	"crypto/sha256"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
)

// TestWindowStatisticsMatchSpec: every scenario's per-window statistics
// follow the spec. The tail bytes per window track TailLightRate × L(t) ×
// mean request bytes; the collision mass swings at least 10x; the heavy
// keys stay near 100 per window at θ (the tail never crosses θ); and the
// profiled ideal is at most 0.3. It runs the default specs, the ones the
// evaluation uses (about 15 s; skipped with -short).
func TestWindowStatisticsMatchSpec(t *testing.T) {
	if testing.Short() {
		t.Skip("generates two full 2 h traces")
	}
	for _, sc := range []string{"step", "ramp"} {
		t.Run(sc, func(t *testing.T) {
			t.Parallel()
			s := DefaultSpec("headtail", sc)
			c := NewCollect(s)
			if err := Generate(s, io.Discard, c.Visit); err != nil {
				t.Fatal(err)
			}
			ws := c.Stats()
			if len(ws) != s.Minutes {
				t.Fatalf("windows = %d, want %d", len(ws), s.Minutes)
			}
			const meanReqBytes = 1000 + 6 // value 200–1800 (mean 1000) + key "t…" of about 6 bytes
			for _, w := range ws {
				want := s.TailLightRate * w.Load * meanReqBytes
				if w.Window == int(s.StepOn) || w.Window == int(s.StepOff) {
					continue // a step edge's window mixes both loads only through rounding
				}
				if got := float64(w.TailBytes); math.Abs(got-want) > 0.1*want {
					t.Errorf("window %d: tail bytes %.0f, want %.0f ± 10%% (L = %.2f)", w.Window, got, want, w.Load)
				}
			}
			p := Summarize(ws, 100)
			p.MaxTailKey = float64(c.MaxTailKey) / p.Theta
			t.Logf("%s: θ %.0f, heavy mean %.1f [%g, %g], ideal %.3f, swing %.1f, quartile swing %.1f, p95 up %.3f, max tail key %.3f θ",
				sc, p.Theta, p.MeanHeavy, p.MinHeavy, p.MaxHeavy, p.Ideal, p.Swing, p.QuartileSwing, p.P95Up, p.MaxTailKey)
			if p.Swing < 10 || p.TailSwing < 10 {
				t.Errorf("collision swing %.1f, tail swing %.1f: want >= 10", p.Swing, p.TailSwing)
			}
			if p.Ideal > 0.3 {
				t.Errorf("ideal %.3f > 0.3", p.Ideal)
			}
			if math.Abs(p.MeanHeavy-100) > 2 || p.MinHeavy < 80 || p.MaxHeavy > 120 {
				t.Errorf("heavy keys mean %.1f in [%g, %g]: want about 100 in every window", p.MeanHeavy, p.MinHeavy, p.MaxHeavy)
			}
			if p.MaxTailKey > 0.3 {
				t.Errorf("largest tail key %.2f θ: the tail must stay well below θ", p.MaxTailKey)
			}
			if p.Start15OverMax > 0.15 {
				t.Errorf("first 15 minutes reach %.2f of the peak collision mass: cms_start would not be undersized", p.Start15OverMax)
			}
		})
	}
}

// TestZipfWindowStatisticsMatchSpec: the zipf model's windows follow the
// spec. Each window's requests track R(t) and its
// distinct keys stay within N(t); the collision mass swings at least 10x;
// θ gives on average 100 heavy keys per window (the count follows the load,
// within 40–250); the profiled ideal is at most 0.35; and the first 15
// minutes stay light. It runs the default specs (about 40 s; skipped with
// -short).
func TestZipfWindowStatisticsMatchSpec(t *testing.T) {
	if testing.Short() {
		t.Skip("generates two full 2 h traces")
	}
	for _, sc := range []string{"step", "ramp"} {
		t.Run(sc, func(t *testing.T) {
			t.Parallel()
			s := DefaultSpec("zipf", sc)
			c := NewCollect(s)
			if err := Generate(s, io.Discard, c.Visit); err != nil {
				t.Fatal(err)
			}
			ws := c.Stats()
			for _, w := range ws {
				mid := float64(w.Window) + 0.5
				if w.Window == int(s.StepOn) || w.Window == int(s.StepOff) {
					continue
				}
				if want, got := s.Rate(mid), float64(w.Requests); math.Abs(got-want) > 0.03*want {
					t.Errorf("window %d: %.0f requests, want %.0f ± 3%%", w.Window, got, want)
				}
				if w.Keys > s.Keys(mid)*11/10 {
					t.Errorf("window %d: %d distinct keys, N = %d", w.Window, w.Keys, s.Keys(mid))
				}
			}
			p := Summarize(ws, 100)
			t.Logf("%s: θ %.0f, heavy mean %.1f [%g, %g], ideal %.3f, swing %.1f, tail swing %.1f, p95 up %.3f",
				sc, p.Theta, p.MeanHeavy, p.MinHeavy, p.MaxHeavy, p.Ideal, p.Swing, p.TailSwing, p.P95Up)
			if p.Swing < 10 || p.TailSwing < 10 {
				t.Errorf("collision swing %.1f, tail swing %.1f: want >= 10", p.Swing, p.TailSwing)
			}
			if p.Ideal > 0.35 {
				t.Errorf("ideal %.3f > 0.35", p.Ideal)
			}
			if math.Abs(p.MeanHeavy-100) > 2 || p.MinHeavy < 40 || p.MaxHeavy > 250 {
				t.Errorf("heavy keys mean %.1f in [%g, %g]: want mean 100 within 40–250", p.MeanHeavy, p.MinHeavy, p.MaxHeavy)
			}
			if p.Start15OverMax > 0.15 {
				t.Errorf("first 15 minutes reach %.2f of the peak collision mass", p.Start15OverMax)
			}
		})
	}
}

// TestZipfSamplerMatchesPMF: rejection-inversion draws follow k^-s / H(n, s)
// for exponents below, at and above 1.
func TestZipfSamplerMatchesPMF(t *testing.T) {
	const n, draws = 50, 400_000
	for _, e := range []float64{0.6, 0.9, 1.0, 1.3} {
		r := rand.New(rand.NewPCG(1, 2))
		z := newZipfSampler(n, e)
		counts := make([]int, n+1)
		for range draws {
			counts[z.draw(r)]++
		}
		norm := 0.0
		for k := 1; k <= n; k++ {
			norm += math.Pow(float64(k), -e)
		}
		for _, k := range []int{1, 2, 5, 20, 50} {
			want := draws * math.Pow(float64(k), -e) / norm
			if got := float64(counts[k]); math.Abs(got-want) > 5*math.Sqrt(want)+0.01*want {
				t.Errorf("s %g: rank %d drawn %.0f times, want %.0f", e, k, got, want)
			}
		}
		if counts[0] != 0 {
			t.Errorf("s %g: drew rank 0", e)
		}
	}
}

// TestShapes pins the load multiplier of each scenario.
func TestShapes(t *testing.T) {
	step, ramp := DefaultSpec("headtail", "step"), DefaultSpec("headtail", "ramp")
	for _, c := range []struct {
		s    Spec
		t    float64
		want float64
	}{
		{step, 10, 1}, {step, 45, 28}, {step, 74.9, 28}, {step, 75, 1},
		{ramp, 19, 1}, {ramp, 70, math.Sqrt(28)}, {ramp, 120, 28},
	} {
		if got := c.s.Load(c.t); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s L(%g) = %g, want %g", c.s.Scenario, c.t, got, c.want)
		}
	}
	z := DefaultSpec("zipf", "ramp")
	if got := z.Keys(10); got != z.KeysLight {
		t.Errorf("zipf N(10) = %d, want %d", got, z.KeysLight)
	}
	if got := z.Keys(120); got != z.KeysHeavy {
		t.Errorf("zipf N(120) = %d, want %d", got, z.KeysHeavy)
	}
	if got, want := z.Keys(70), int(math.Round(math.Sqrt(float64(z.KeysLight)*float64(z.KeysHeavy)))); got != want {
		t.Errorf("zipf N(70) = %d, want %d (geometric midpoint)", got, want)
	}
}

// TestDeterministicAndReadable: the same seed writes the same bytes, and
// the harness's cache trace reader reads them back in timestamp order with
// the bytes the generator accounted.
func TestDeterministicAndReadable(t *testing.T) {
	for _, model := range []string{"zipf", "headtail"} {
		t.Run(model, func(t *testing.T) { checkDeterministicAndReadable(t, DefaultSpec(model, "step")) })
	}
}

func checkDeterministicAndReadable(t *testing.T, s Spec) {
	s.Minutes = 3
	var a, b bytes.Buffer
	var visited uint64
	if err := Generate(s, &a, func(_ int, _ string, n uint64) { visited += n }); err != nil {
		t.Fatal(err)
	}
	if err := Generate(s, &b, nil); err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(a.Bytes()) != sha256.Sum256(b.Bytes()) {
		t.Fatal("same spec wrote different bytes")
	}
	s.Seed++
	var c bytes.Buffer
	Generate(s, &c, nil)
	if bytes.Equal(a.Bytes(), c.Bytes()) {
		t.Fatal("a different seed wrote the same bytes")
	}
	path := filepath.Join(t.TempDir(), "trace.csv")
	if err := os.WriteFile(path, a.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	var read uint64
	var last time.Time
	err := pcapanomaly.ReadCacheTrace(path, func(e pcapanomaly.Event) error {
		if e.Timestamp.Before(last) {
			t.Fatalf("timestamp %v before %v", e.Timestamp, last)
		}
		last = e.Timestamp
		read += e.Bytes
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read != visited {
		t.Fatalf("reader summed %d bytes, generator %d", read, visited)
	}
	if want := time.Unix(s.Start+3*60-1, 0).UTC(); !last.Equal(want) {
		t.Fatalf("last timestamp %v, want %v", last, want)
	}
}
