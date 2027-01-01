package e2e

import (
	"fmt"
	"io"
	"time"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
)

// Trace is the replay timeline built from one or more pcaps played back to
// back. Trace time is file 0's capture time; each next file is shifted so its
// first packet lands on the first flush boundary after the previous file's
// last packet.
type Trace struct {
	Paths      []string
	Offsets    []time.Duration // added to file i's capture timestamps
	FileStarts []time.Time     // trace time of file i's first packet
	Start      time.Time       // trace time of the first packet
	End        time.Time       // every packet before End is in the trace
	Packets    uint64
	Bytes      uint64
}

// WalkTrace streams the packets of paths in trace time and returns the
// timeline. A .csv path is a cache request trace (ReadCacheTrace): one event
// per request. duration > 0 cuts the trace at Start+duration.
func WalkTrace(paths []string, flush, duration time.Duration, visit func(pcapanomaly.Event) error) (Trace, error) {
	t := Trace{Paths: paths}
	var last, cut time.Time
	stopped := false
	for i, path := range paths {
		var offset time.Duration
		first := true
		read := func(visit func(pcapanomaly.Event) error) error {
			return pcapanomaly.ReadMAWI(path, time.Time{}, time.Time{}, visit)
		}
		if pcapanomaly.IsCacheTrace(path) {
			read = func(visit func(pcapanomaly.Event) error) error { return pcapanomaly.ReadCacheTrace(path, visit) }
		}
		err := read(func(e pcapanomaly.Event) error {
			if first {
				first = false
				if i == 0 {
					t.Start = e.Timestamp
					if duration > 0 {
						cut = t.Start.Add(duration)
					}
				} else {
					offset = floorTo(last, flush).Add(flush).Sub(e.Timestamp)
				}
				t.Offsets = append(t.Offsets, offset)
				t.FileStarts = append(t.FileStarts, e.Timestamp.Add(offset))
			}
			e.Timestamp = e.Timestamp.Add(offset)
			if !cut.IsZero() && !e.Timestamp.Before(cut) {
				stopped = true
				return io.EOF
			}
			if e.Timestamp.After(last) {
				last = e.Timestamp
			}
			t.Packets++
			t.Bytes += e.Bytes
			return visit(e)
		})
		if err != nil {
			return t, fmt.Errorf("%s: %w", path, err)
		}
		if first {
			return t, fmt.Errorf("%s: no IP packets or requests", path)
		}
		if stopped {
			break
		}
	}
	t.End = floorTo(last, flush).Add(flush)
	if stopped && cut.Before(t.End) {
		t.End = cut
	}
	return t, nil
}

// floorTo floors t onto the Unix-epoch grid of step d, the grid the sketch
// cache's tumbling windows use.
func floorTo(t time.Time, d time.Duration) time.Time {
	return time.Unix(0, floorDiv(t.UnixNano(), int64(d))*int64(d)).UTC()
}

func ceilTo(t time.Time, d time.Duration) time.Time {
	f := floorTo(t, d)
	if f.Before(t) {
		f = f.Add(d)
	}
	return f
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// LiveStart is the trace time the live phase starts: the first window
// boundary at least preload after the trace start.
func LiveStart(traceStart time.Time, preload, window time.Duration) time.Time {
	return ceilTo(traceStart.Add(preload), window)
}

// TimeShift is the whole number of windows added to every trace timestamp so
// the replay writes current timestamps: no retention deletes the data and the
// head stays normal, and trace window boundaries stay window boundaries.
//
// At speedup 1, liveStart lands at or just before now. Faster than real time
// the live trace outruns the wall clock, and remote write rejects samples
// more than 10 minutes ahead of it, so liveStart is placed liveDuration *
// (1 - 1/speedup) before now: the trace end then lands at about the wall time
// the live phase ends, and no sample is ahead of the wall clock.
func TimeShift(now, liveStart time.Time, liveDuration time.Duration, speedup float64, window time.Duration) time.Duration {
	ahead := time.Duration(0)
	if speedup > 1 {
		ahead = liveDuration - time.Duration(float64(liveDuration)/speedup)
	}
	return time.Duration(floorDiv(int64(now.Add(-ahead).Sub(liveStart)), int64(window)) * int64(window))
}

// Pacing maps live trace time to wall-clock time: trace time TraceStart is
// replayed at WallStart and advances Speedup times faster than the wall clock.
type Pacing struct {
	TraceStart, WallStart time.Time
	Speedup               float64
}

// WallAt is when trace time t is due.
func (p Pacing) WallAt(t time.Time) time.Time {
	return p.WallStart.Add(time.Duration(float64(t.Sub(p.TraceStart)) / p.Speedup))
}

// TraceAt is the trace time due at wall time w.
func (p Pacing) TraceAt(w time.Time) time.Time {
	return p.TraceStart.Add(time.Duration(float64(w.Sub(p.WallStart)) * p.Speedup))
}

// QuerySchedule returns the live-phase evaluation timestamps in trace time:
// every multiple of step and every window boundary in [liveStart, end]. It is
// a function of the trace alone, so every arm is queried at the same trace
// timestamps.
func QuerySchedule(liveStart, end time.Time, step, window time.Duration) []time.Time {
	g := OracleResolution(step, window)
	var out []time.Time
	for t := ceilTo(liveStart, g); !t.After(end); t = t.Add(g) {
		ns := t.UnixNano()
		if ns%int64(step) == 0 || ns%int64(window) == 0 {
			out = append(out, t)
		}
	}
	return out
}

// EvalTime snaps a query issued at trace time t to the evaluation timestamp
// the sketch cache can answer: the latest window boundary at or before t, so
// the query range covers whole tumbling windows. A range off the window grid
// is declined by the sketch cache and answered by the engine.
func EvalTime(t time.Time, window time.Duration) time.Time {
	return floorTo(t, window)
}

// EvalTimes returns the distinct EvalTime of every scheduled query, in order.
func EvalTimes(schedule []time.Time, window time.Duration) []time.Time {
	var out []time.Time
	for _, t := range schedule {
		e := EvalTime(t, window)
		if len(out) == 0 || !out[len(out)-1].Equal(e) {
			out = append(out, e)
		}
	}
	return out
}

// OracleResolution is the coarsest grid holding every scheduled timestamp:
// gcd(step, window). The exact oracle buckets packets at this resolution.
func OracleResolution(step, window time.Duration) time.Duration {
	a, b := int64(step), int64(window)
	for b != 0 {
		a, b = b, a%b
	}
	return time.Duration(a)
}

// RangeSchedule is the live queries over one range W: one per slot, each
// evaluated at EvalTime(slot).
type RangeSchedule struct {
	Range time.Duration
	Slots []time.Time // trace time, ascending
}

// RangeSchedules splits schedule into one RangeSchedule per range. A slot
// is kept for W only when the range it evaluates, (EvalTime(slot)-W,
// EvalTime(slot)], starts at or after firstWindowStart (the trace's first
// whole window): earlier, the trace holds fewer than W/window whole
// windows, so the query is skipped rather than answered over a partial
// range (RangeCovered).
func RangeSchedules(schedule []time.Time, ranges []time.Duration, window time.Duration, firstWindowStart time.Time) []RangeSchedule {
	out := make([]RangeSchedule, 0, len(ranges))
	for _, w := range ranges {
		rs := RangeSchedule{Range: w}
		for _, t := range schedule {
			if RangeCovered(EvalTime(t, window), w, firstWindowStart) {
				rs.Slots = append(rs.Slots, t)
			}
		}
		out = append(out, rs)
	}
	return out
}

// FirstWindowStart is the start of the trace's first whole window.
func FirstWindowStart(traceStart time.Time, window time.Duration) time.Time {
	return ceilTo(traceStart, window)
}
