package main

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
)

// Spec is one synthetic cache request trace whose load changes over time.
//
// Model "zipf" (the default): every request draws its key from one Zipf
// distribution with exponent Zipf over the ranks 1..N(t), at R(t) requests
// per minute. Load comes from both: R(t) = RateLight × L(t) and N(t) grows
// geometrically with L from KeysLight (L = 1) to KeysHeavy (L = Swing). The
// top ranks are the heavy keys; adding requests and new rare keys grows the
// collision mass faster than the heavy keys' bytes.
//
// Model "headtail" (the first design, -model headtail): each request picks
// its key from one of two parts:
//
//   - the head: HeadKeys hot keys with Zipf(HeadZipf) popularity at a
//     constant HeadRate requests per minute. At the chosen θ about 100 of
//     them are heavy in every window.
//   - the tail: a flat (uniform) draw over Universe(t) = TailRate(t) /
//     TailReqsPerKey keys at TailRate(t) = TailLightRate × L(t) requests
//     per minute. Every tail key gets a few requests per window, far below
//     θ, so the tail only adds collision mass: it is the load that grows.
//
// L(t) is the scenario's load multiplier, between 1 (light) and Swing
// (heavy).
type Spec struct {
	Scenario string  // step or ramp
	Model    string  // zipf or headtail
	Minutes  int     // trace length in 1-minute windows
	Seed     uint64  // RNG seed; the same Spec writes the same bytes
	Start    int64   // first timestamp, seconds (a multiple of 60)
	Swing    float64 // L at the heaviest point

	// zipf model.
	Zipf                 float64 // Zipf exponent over all keys' ranks
	KeysLight, KeysHeavy int     // N at L = 1 and at L = Swing
	RateLight            float64 // requests per minute at L = 1

	// headtail model.
	HeadKeys       int     // hot keys
	HeadZipf       float64 // Zipf exponent over the hot keys' ranks
	HeadRate       float64 // hot-key requests per minute
	TailLightRate  float64 // tail requests per minute at L = 1
	TailReqsPerKey float64 // mean requests per tail key per minute

	// step: light until StepOn, heavy (L = Swing) until StepOff, light after (minutes).
	StepOn, StepOff float64
	// ramp: light for RampFlat minutes, then L grows geometrically to Swing at the trace end.
	RampFlat float64
}

// DefaultSpec returns the scenario's spec with the documented defaults for
// the model ("zipf" or "headtail").
func DefaultSpec(model, scenario string) Spec {
	s := Spec{Scenario: scenario, Model: model, Minutes: 120, Seed: 1, Start: 86400, StepOn: 45, StepOff: 75, RampFlat: 20}
	switch model {
	case "headtail":
		s.HeadKeys, s.HeadZipf, s.HeadRate, s.TailLightRate, s.TailReqsPerKey, s.Swing = 250, 1.0, 60000, 24000, 2, 28
	default:
		s.Zipf, s.KeysLight, s.KeysHeavy, s.RateLight, s.Swing = 0.9, 2000, 20_000_000, 60000, 10
	}
	return s
}

// Rate is the requests per minute at trace time t minutes.
func (s Spec) Rate(t float64) float64 {
	if s.Model == "headtail" {
		return s.HeadRate + s.TailLightRate*s.Load(t)
	}
	return s.RateLight * s.Load(t)
}

// Keys is the zipf model's N(t): KeysLight × (KeysHeavy/KeysLight)^(log L / log Swing).
func (s Spec) Keys(t float64) int {
	f := 0.0
	if s.Swing > 1 {
		f = math.Log(s.Load(t)) / math.Log(s.Swing)
	}
	return max(1, int(math.Round(float64(s.KeysLight)*math.Pow(float64(s.KeysHeavy)/float64(s.KeysLight), f))))
}

// Load is L at trace time t minutes.
func (s Spec) Load(t float64) float64 {
	switch s.Scenario {
	case "step":
		if t >= s.StepOn && t < s.StepOff {
			return s.Swing
		}
		return 1
	case "ramp":
		if t < s.RampFlat {
			return 1
		}
		return math.Pow(s.Swing, math.Min(1, (t-s.RampFlat)/(float64(s.Minutes)-s.RampFlat)))
	}
	panic("unknown scenario " + s.Scenario)
}

// Validate rejects specs the generator cannot honour.
func (s Spec) Validate() error {
	switch s.Scenario {
	case "step", "ramp":
	default:
		return fmt.Errorf("scenario %q: want step or ramp", s.Scenario)
	}
	if s.Minutes <= 0 || s.Swing < 1 {
		return fmt.Errorf("minutes must be positive and swing >= 1")
	}
	switch s.Model {
	case "zipf":
		if s.Zipf <= 0 || s.KeysLight <= 0 || s.KeysHeavy < s.KeysLight || s.RateLight <= 0 {
			return fmt.Errorf("zipf: exponent, keys and rate must be positive and keys heavy >= keys light")
		}
	case "headtail":
		if s.HeadKeys <= 0 || s.HeadRate <= 0 || s.TailLightRate <= 0 || s.TailReqsPerKey <= 0 {
			return fmt.Errorf("headtail: head keys, rates and requests per key must be positive")
		}
	default:
		return fmt.Errorf("model %q: want zipf or headtail", s.Model)
	}
	if s.Start%60 != 0 {
		return fmt.Errorf("start %d is not a multiple of 60", s.Start)
	}
	return nil
}

// headKey and tailKey name the keys; a key's value size is fixed by its name.
func headKey(rank int) string { return "h" + strconv.Itoa(rank) }
func tailKey(id int) string   { return "t" + strconv.Itoa(id) }
func zipfKey(rank int) string { return "k" + strconv.Itoa(rank) }

// zipfSampler draws ranks 1..n with P(k) ∝ k^-s for any s > 0, by
// rejection-inversion (Hörmann and Derflinger 1996): O(1) per draw with no
// table, so n can change every second.
type zipfSampler struct {
	s, hx1, hn, shift float64
	n                 int
}

func newZipfSampler(n int, s float64) zipfSampler {
	z := zipfSampler{s: s, n: n}
	z.hx1 = z.hIntegral(1.5) - 1
	z.hn = z.hIntegral(float64(n) + 0.5)
	z.shift = 2 - z.hIntegralInverse(z.hIntegral(2.5)-z.h(2))
	return z
}

// helper1 is log1p(x)/x and helper2 is expm1(x)/x, both 1 at x = 0.
func helper1(x float64) float64 {
	if math.Abs(x) > 1e-8 {
		return math.Log1p(x) / x
	}
	return 1 - x/2
}
func helper2(x float64) float64 {
	if math.Abs(x) > 1e-8 {
		return math.Expm1(x) / x
	}
	return 1 + x/2
}

// hIntegral is ∫ x^-s dx = (x^(1-s) - 1)/(1-s) (log x at s = 1).
func (z zipfSampler) hIntegral(x float64) float64 {
	lx := math.Log(x)
	return helper2((1-z.s)*lx) * lx
}
func (z zipfSampler) h(x float64) float64 { return math.Exp(-z.s * math.Log(x)) }
func (z zipfSampler) hIntegralInverse(x float64) float64 {
	t := math.Max(x*(1-z.s), -1)
	return math.Exp(helper1(t) * x)
}

func (z zipfSampler) draw(r *rand.Rand) int {
	for {
		u := z.hn + r.Float64()*(z.hx1-z.hn)
		x := z.hIntegralInverse(u)
		k := min(max(int(x+0.5), 1), z.n)
		if float64(k)-x <= z.shift || u >= z.hIntegral(float64(k)+0.5)-z.h(float64(k)) {
			return k
		}
	}
}

// valueSize is a key's value size in bytes: 200–1800, mean 1000, a hash
// of the key so every request of a key touches the same size.
func valueSize(key string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(key); i++ {
		h = (h ^ uint64(key[i])) * 1099511628211
	}
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	return 200 + h%1601
}

// RequestBytes is what one request of key adds to cache_request_bytes:
// key_size + value_size, as the cache trace reader sums them.
func RequestBytes(key string) uint64 { return uint64(len(key)) + valueSize(key) }

// poisson draws a Poisson(mean) count: exact for small means, the rounded
// normal approximation above 64.
func poisson(r *rand.Rand, mean float64) int {
	if mean <= 0 {
		return 0
	}
	if mean > 64 {
		n := int(math.Round(mean + math.Sqrt(mean)*r.NormFloat64()))
		return max(n, 0)
	}
	l, k, p := math.Exp(-mean), 0, 1.0
	for {
		p *= r.Float64()
		if p <= l {
			return k
		}
		k++
	}
}

// Generate writes the trace as CSV lines
// timestamp,key,key_size,value_size,client_id,op,ttl in timestamp order
// and calls visit (if non-nil) with every request's key and bytes per
// window index.
func Generate(s Spec, w io.Writer, visit func(window int, key string, bytes uint64)) error {
	if err := s.Validate(); err != nil {
		return err
	}
	r := rand.New(rand.NewPCG(s.Seed, 0x5eed5eed))
	cdf := make([]float64, max(s.HeadKeys, 0))
	sum := 0.0
	for i := range cdf {
		sum += math.Pow(float64(i+1), -s.HeadZipf)
		cdf[i] = sum
	}
	for i := range cdf {
		cdf[i] /= sum
	}
	bw := bufio.NewWriterSize(w, 1<<20)
	line := make([]byte, 0, 64)
	emit := func(ts int64, key string, win int) {
		vs := valueSize(key)
		if visit != nil {
			visit(win, key, uint64(len(key))+vs)
		}
		line = line[:0]
		line = strconv.AppendInt(line, ts, 10)
		line = append(line, ',')
		line = append(line, key...)
		line = append(line, ',')
		line = strconv.AppendInt(line, int64(len(key)), 10)
		line = append(line, ',')
		line = strconv.AppendUint(line, vs, 10)
		line = append(line, ",1,get,0\n"...)
		bw.Write(line)
	}
	for sec := 0; sec < s.Minutes*60; sec++ {
		win := sec / 60
		t := (float64(sec) + 0.5) / 60
		ts := s.Start + int64(sec)
		if s.Model == "zipf" {
			z := newZipfSampler(s.Keys(t), s.Zipf)
			for n := poisson(r, s.Rate(t)/60); n > 0; n-- {
				emit(ts, zipfKey(z.draw(r)), win)
			}
			continue
		}
		tailRate := s.TailLightRate * s.Load(t)
		universe := max(1, int(math.Round(tailRate/s.TailReqsPerKey)))
		nh, nt := poisson(r, s.HeadRate/60), poisson(r, tailRate/60)
		// Interleave the second's head and tail requests in random order.
		for nh+nt > 0 {
			if r.IntN(nh+nt) < nh {
				nh--
				emit(ts, headKey(1+sort.SearchFloat64s(cdf, r.Float64())), win)
			} else {
				nt--
				emit(ts, tailKey(r.IntN(universe)), win)
			}
		}
	}
	return bw.Flush()
}

// WindowStats is one 1-minute window's exact statistics.
type WindowStats struct {
	Window        int
	Load          float64 // L at the window's middle
	Requests      int
	Keys          int // distinct keys
	TotalBytes    uint64
	Top100Bytes   uint64   // bytes of the 100 largest keys
	CollisionMass uint64   // TotalBytes - Top100Bytes: the profile's tail mass
	TailBytes     uint64   // headtail: bytes of tail-part keys (t*); zipf: bytes of ranks above 100
	sums          []uint64 // per-key bytes, descending
}

// Collect turns Generate's visits into per-window statistics, one window
// at a time (Generate visits windows in order).
type Collect struct {
	spec       Spec
	cur        int
	keys       map[string]uint64
	reqs       int
	out        []WindowStats
	MaxTailKey uint64 // headtail: largest tail key's bytes in any window
}

func NewCollect(s Spec) *Collect { return &Collect{spec: s, keys: map[string]uint64{}} }

func (c *Collect) Visit(w int, key string, b uint64) {
	for c.cur < w {
		c.flush()
	}
	c.keys[key] += b
	c.reqs++
}

// keepSums bounds the per-key sums kept per window: enough to count heavy
// keys at any θ near the 100th largest key.
const keepSums = 5000

func (c *Collect) flush() {
	ws := WindowStats{Window: c.cur, Load: c.spec.Load(float64(c.cur) + 0.5), Requests: c.reqs, Keys: len(c.keys)}
	for k, v := range c.keys {
		ws.TotalBytes += v
		ws.sums = append(ws.sums, v)
		switch k[0] {
		case 't':
			ws.TailBytes += v
			c.MaxTailKey = max(c.MaxTailKey, v)
		case 'k':
			if rank, _ := strconv.Atoi(k[1:]); rank > 100 {
				ws.TailBytes += v
			}
		}
	}
	sort.Slice(ws.sums, func(i, j int) bool { return ws.sums[i] > ws.sums[j] })
	for i := 0; i < len(ws.sums) && i < 100; i++ {
		ws.Top100Bytes += ws.sums[i]
	}
	ws.CollisionMass = ws.TotalBytes - ws.Top100Bytes
	ws.sums = ws.sums[:min(len(ws.sums), keepSums)]
	c.out = append(c.out, ws)
	c.cur++
	c.keys, c.reqs = map[string]uint64{}, 0
}

// Stats returns every window of the spec in order.
func (c *Collect) Stats() []WindowStats {
	for c.cur < c.spec.Minutes {
		c.flush()
	}
	return c.out
}

// HeavyCount is the number of keys above theta in the window.
func (w WindowStats) HeavyCount(theta float64) int {
	return sort.Search(len(w.sums), func(i int) bool { return float64(w.sums[i]) <= theta })
}

// Theta is the θ_1m at which the windows hold on average target heavy keys
// (keys with more than θ bytes), found by bisection.
func Theta(ws []WindowStats, target float64) float64 {
	mean := func(th float64) float64 {
		n := 0
		for _, w := range ws {
			n += w.HeavyCount(th)
		}
		return float64(n) / float64(len(ws))
	}
	lo, hi := 1.0, 1.0
	for _, w := range ws {
		if len(w.sums) > 0 {
			hi = math.Max(hi, float64(w.sums[0]))
		}
	}
	for range 100 {
		mid := math.Sqrt(lo * hi)
		if mean(mid) > target {
			lo = mid
		} else {
			hi = mid
		}
	}
	return math.Round(hi)
}

// Profile is the trace-level summary the profiling model reads.
type Profile struct {
	Theta                         float64
	MeanHeavy, MinHeavy, MaxHeavy float64
	Ideal                         float64 // mean / max collision mass
	IdealP95                      float64 // mean / p95 collision mass
	Swing                         float64 // max / min collision mass
	TailSwing                     float64 // max / min tail bytes
	QuartileSwing                 float64 // mean collision mass of the heaviest / lightest quarter of windows
	MaxUp, P95Up                  float64 // window-to-window collision mass ratio: max and p95
	MaxTailKey                    float64 // largest tail key's bytes in any window, in units of θ
	Start15OverMax                float64 // max collision mass in the first 15 windows / overall max
	PredictedRatio                float64 // min(1, 1.7 × Ideal)
}

func q(v []float64, p float64) float64 {
	v = append([]float64(nil), v...)
	sort.Float64s(v)
	return v[max(0, min(len(v)-1, int(math.Ceil(p*float64(len(v))))-1))]
}

// Summarize computes the Profile at θ chosen for target heavy keys per window.
func Summarize(ws []WindowStats, target float64) Profile {
	p := Profile{Theta: Theta(ws, target), MinHeavy: math.Inf(1)}
	var cm, tail []float64
	mean := 0.0
	for _, w := range ws {
		h := float64(w.HeavyCount(p.Theta))
		p.MeanHeavy += h / float64(len(ws))
		p.MinHeavy, p.MaxHeavy = math.Min(p.MinHeavy, h), math.Max(p.MaxHeavy, h)
		cm = append(cm, float64(w.CollisionMass))
		tail = append(tail, float64(w.TailBytes))
		mean += float64(w.CollisionMass) / float64(len(ws))
	}
	mx, mn := q(cm, 1), q(cm, 0)
	p.Ideal, p.IdealP95, p.Swing = mean/mx, mean/q(cm, 0.95), mx/mn
	p.TailSwing = q(tail, 1) / q(tail, 0)
	sorted := append([]float64(nil), cm...)
	sort.Float64s(sorted)
	n4 := max(1, len(sorted)/4)
	lo, hi := 0.0, 0.0
	for i := 0; i < n4; i++ {
		lo += sorted[i]
		hi += sorted[len(sorted)-1-i]
	}
	p.QuartileSwing = hi / lo
	var ups []float64
	for i := 1; i < len(cm); i++ {
		ups = append(ups, cm[i]/cm[i-1])
	}
	if len(ups) > 0 {
		p.MaxUp, p.P95Up = q(ups, 1), q(ups, 0.95)
	}
	s15 := 0.0
	for i := 0; i < len(cm) && i < 15; i++ {
		s15 = math.Max(s15, cm[i])
	}
	p.Start15OverMax = s15 / mx
	p.PredictedRatio = math.Min(1, 1.7*p.Ideal)
	return p
}
