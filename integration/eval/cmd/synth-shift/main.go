// Command synth-shift writes a synthetic cache request trace whose load
// changes over time (step or ramp), in the Twitter cache trace CSV format
// the e2e harness reads (-labels cache-key). The default model draws every
// key from one Zipf distribution whose request rate and key count grow
// with the load; -model headtail keeps the first design (fixed hot keys
// plus a flat tail that carries the load).
//
//	go run ./eval/cmd/synth-shift -scenario ramp -out ramp.csv -stats ramp-windows.csv
//
// It also profiles what it wrote: per-window exact statistics (-stats),
// θ_1m for an average of -heavy heavy keys per window, and the profiling
// model's ideal = mean / max collision mass (bytes outside the top 100
// keys), printed as JSON on stdout.
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
)

func main() {
	scenario := flag.String("scenario", "ramp", "step or ramp")
	out := flag.String("out", "", "trace CSV to write; empty only profiles")
	statsOut := flag.String("stats", "", "per-window statistics CSV to write")
	heavy := flag.Float64("heavy", 100, "θ_1m is chosen for this many heavy keys per window on average")
	model := "zipf"
	for i, a := range os.Args[1:] { // the model picks the other flags' defaults
		if v, ok := strings.CutPrefix(strings.TrimLeft(a, "-"), "model="); ok {
			model = v
		} else if strings.TrimLeft(a, "-") == "model" && i+2 < len(os.Args) {
			model = os.Args[i+2]
		}
	}
	d := DefaultSpec(model, "ramp")
	flag.StringVar(&d.Model, "model", d.Model, "zipf (one Zipf over all keys) or headtail (hot keys plus a flat tail)")
	flag.Float64Var(&d.Zipf, "zipf", d.Zipf, "zipf: exponent over all keys' ranks")
	flag.IntVar(&d.KeysLight, "keys-light", d.KeysLight, "zipf: keys N at load 1")
	flag.IntVar(&d.KeysHeavy, "keys-heavy", d.KeysHeavy, "zipf: keys N at the heaviest load")
	flag.Float64Var(&d.RateLight, "rate", d.RateLight, "zipf: requests per minute at load 1")
	flag.IntVar(&d.Minutes, "minutes", d.Minutes, "trace length in 1-minute windows")
	flag.Uint64Var(&d.Seed, "seed", d.Seed, "RNG seed")
	flag.Int64Var(&d.Start, "start", d.Start, "first timestamp, seconds (a multiple of 60)")
	flag.IntVar(&d.HeadKeys, "head-keys", d.HeadKeys, "headtail: hot keys")
	flag.Float64Var(&d.HeadZipf, "head-zipf", d.HeadZipf, "headtail: Zipf exponent of the hot keys")
	flag.Float64Var(&d.HeadRate, "head-rate", d.HeadRate, "headtail: hot-key requests per minute")
	flag.Float64Var(&d.TailLightRate, "tail-rate", d.TailLightRate, "headtail: tail requests per minute at load 1")
	flag.Float64Var(&d.TailReqsPerKey, "tail-reqs-per-key", d.TailReqsPerKey, "headtail: mean requests per tail key per minute")
	flag.Float64Var(&d.Swing, "swing", d.Swing, "load multiplier at the heaviest point (zipf: request rate ratio)")
	flag.Float64Var(&d.StepOn, "step-on", d.StepOn, "step: heavy phase start (minutes)")
	flag.Float64Var(&d.StepOff, "step-off", d.StepOff, "step: heavy phase end (minutes)")
	flag.Float64Var(&d.RampFlat, "ramp-flat", d.RampFlat, "ramp: light minutes before the geometric growth")
	flag.Parse()
	d.Scenario = *scenario

	var w io.Writer = io.Discard
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		w = f
	}
	c := NewCollect(d)
	if err := Generate(d, w, c.Visit); err != nil {
		log.Fatal(err)
	}
	ws := c.Stats()
	p := Summarize(ws, *heavy)
	p.MaxTailKey = float64(c.MaxTailKey) / p.Theta
	if *statsOut != "" {
		if err := writeStats(*statsOut, ws, p.Theta); err != nil {
			log.Fatal(err)
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", " ")
	if err := enc.Encode(struct {
		Spec    Spec
		Profile Profile
	}{d, p}); err != nil {
		log.Fatal(err)
	}
}

func writeStats(path string, ws []WindowStats, theta float64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	cw := csv.NewWriter(f)
	cw.Write([]string{"window", "load", "requests", "keys", "total_bytes", "top100_bytes", "collision_mass", "tail_bytes", "heavy_keys"})
	u := func(v uint64) string { return strconv.FormatUint(v, 10) }
	for _, x := range ws {
		cw.Write([]string{strconv.Itoa(x.Window), strconv.FormatFloat(x.Load, 'f', 4, 64), strconv.Itoa(x.Requests), strconv.Itoa(x.Keys),
			u(x.TotalBytes), u(x.Top100Bytes), u(x.CollisionMass), u(x.TailBytes), strconv.Itoa(x.HeavyCount(theta))})
	}
	cw.Flush()
	return cw.Error()
}
