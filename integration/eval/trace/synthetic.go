package trace

import (
	"hash/fnv"
	"math"
	"math/rand"
	"sort"
)

// SkewPhase is one segment of a series' time-varying Zipf skew schedule --
// mirrors SCREAM's own motivation for dynamic sizing (its Figure 1a:
// traffic skew changes over time, e.g. during a DDoS) and self-mending's
// own story of adapting a window's width as its traffic changes.
type SkewPhase struct {
	Duration int64   // how long this phase lasts, ms
	Skew     float64 // Zipf exponent s for this phase; 0 = uniform, larger = more skewed
}

// SeriesSpec configures one synthetic series.
type SeriesSpec struct {
	ID         string
	NumValues  int   // size of the value domain; values drawn are 0..NumValues-1
	IntervalMS int64 // fixed inter-arrival time between this series' samples
	// PointsPerWindow generates this many real observations in every WindowMS
	// interval. Multiple observations may share a millisecond timestamp. When
	// positive, this mode takes precedence over IntervalMS.
	PointsPerWindow int
	WindowMS        int64
	Phases          []SkewPhase // skew schedule; cycles if the trace outlasts one pass through it
}

// GenConfig configures a synthetic trace.
type GenConfig struct {
	Series   []SeriesSpec
	Duration int64 // total trace span, ms
	Seed     int64
}

// Generate builds a deterministic (seeded) synthetic trace: one Zipf-
// distributed value stream per series, sampled at a fixed rate, with skew
// that can vary over time per SeriesSpec.Phases.
func Generate(cfg GenConfig) *Trace {
	tr := &Trace{Series: make(map[string][]Sample, len(cfg.Series)), Duration: cfg.Duration}
	for _, spec := range cfg.Series {
		tr.Series[spec.ID] = generateSeries(spec, cfg.Duration, cfg.Seed)
	}
	return tr
}

func generateSeries(spec SeriesSpec, duration, seed int64) []Sample {
	if ((spec.PointsPerWindow <= 0 || spec.WindowMS <= 0) && spec.IntervalMS <= 0) || len(spec.Phases) == 0 || spec.NumValues <= 0 {
		return nil
	}
	var totalPhase int64
	for _, p := range spec.Phases {
		totalPhase += p.Duration
	}
	if totalPhase <= 0 {
		return nil
	}

	rng := rand.New(rand.NewSource(seed ^ seriesSeed(spec.ID)))
	capacity := int64(0)
	if spec.PointsPerWindow > 0 && spec.WindowMS > 0 {
		capacity = ((duration + spec.WindowMS - 1) / spec.WindowMS) * int64(spec.PointsPerWindow)
	} else {
		capacity = duration/spec.IntervalMS + 1
	}
	samples := make([]Sample, 0, capacity)

	var dist *zipfDist
	curPhase := -1
	appendAt := func(t int64) {
		phase := phaseAt(spec.Phases, totalPhase, t)
		if phase != curPhase {
			dist = newZipfDist(spec.NumValues, spec.Phases[phase].Skew)
			curPhase = phase
		}
		samples = append(samples, Sample{T: t, Value: float64(dist.sample(rng))})
	}
	if spec.PointsPerWindow > 0 && spec.WindowMS > 0 {
		for start := int64(0); start < duration; start += spec.WindowMS {
			for i := 0; i < spec.PointsPerWindow; i++ {
				t := start + int64(i)*spec.WindowMS/int64(spec.PointsPerWindow)
				if t < duration {
					appendAt(t)
				}
			}
		}
	} else {
		for t := int64(0); t < duration; t += spec.IntervalMS {
			appendAt(t)
		}
	}
	return samples
}

// phaseAt returns the index into phases active at time t, cycling every
// totalPhase.
func phaseAt(phases []SkewPhase, totalPhase, t int64) int {
	rel := t % totalPhase
	var acc int64
	for i, p := range phases {
		acc += p.Duration
		if rel < acc {
			return i
		}
	}
	return len(phases) - 1
}

func seriesSeed(id string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	return int64(h.Sum64())
}

// zipfDist is a precomputed discrete Zipf-like distribution over
// {0,...,n-1}: P(i) ∝ 1/(i+1)^s. s=0 is uniform; larger s concentrates mass
// on low-numbered values -- the "few heavy items" skew this package needs to
// vary smoothly (including down to exactly uniform) across a trace's
// phases, which Go's own math/rand.NewZipf can't do (it requires s > 1).
type zipfDist struct {
	cdf []float64 // cumulative, cdf[n-1] == 1
}

func newZipfDist(n int, s float64) *zipfDist {
	weights := make([]float64, n)
	var sum float64
	for i := 0; i < n; i++ {
		w := 1.0 / math.Pow(float64(i+1), s)
		weights[i] = w
		sum += w
	}
	cdf := make([]float64, n)
	var acc float64
	for i, w := range weights {
		acc += w / sum
		cdf[i] = acc
	}
	return &zipfDist{cdf: cdf}
}

func (z *zipfDist) sample(rng *rand.Rand) int {
	u := rng.Float64()
	i := sort.Search(len(z.cdf), func(i int) bool { return z.cdf[i] >= u })
	if i >= len(z.cdf) {
		i = len(z.cdf) - 1
	}
	return i
}
