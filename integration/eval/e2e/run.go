package e2e

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
)

// Process is one running patched-Prometheus arm.
type Process struct {
	Arm     Arm
	URL     string
	DataDir string
	LogPath string
	cmd     *exec.Cmd
	exited  chan error
}

// ProcessConfig says how to start one arm.
type ProcessConfig struct {
	Binary, PromConfig string
	Dir                string // the arm's TSDB and log go here
	Port               int
	SketchConfigPath   string // empty for the exact arm
	CPUs               string // optional taskset CPU list, e.g. "0-7"
	// QueryTimeout and QueryMaxSamples, if set, are passed as
	// --query.timeout and --query.max-samples: the engine's defaults (2m,
	// 50M samples) fail an exact query over a long range.
	QueryTimeout    time.Duration
	QueryMaxSamples int
}

// StartPrometheus starts the binary for arm on 127.0.0.1:Port with a fresh
// data directory, passing SketchConfigPath as --sketch-cache.config-file, and
// waits until /-/ready answers. If the process exits first, the error carries
// the tail of its log, e.g. the strict YAML rejection of a config key the
// binary does not know.
func StartPrometheus(ctx context.Context, arm Arm, c ProcessConfig) (*Process, error) {
	dataDir := filepath.Join(c.Dir, string(arm)+"-tsdb")
	if entries, err := os.ReadDir(dataDir); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("refusing to reuse non-empty TSDB %s", dataDir)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", c.Port)
	args := []string{
		c.Binary,
		"--config.file=" + c.PromConfig,
		"--storage.tsdb.path=" + dataDir,
		"--web.listen-address=" + addr,
		"--web.enable-remote-write-receiver",
	}
	if c.SketchConfigPath != "" {
		args = append(args, "--sketch-cache.config-file="+c.SketchConfigPath)
	}
	if c.QueryTimeout > 0 {
		args = append(args, "--query.timeout="+c.QueryTimeout.String())
	}
	if c.QueryMaxSamples > 0 {
		args = append(args, fmt.Sprintf("--query.max-samples=%d", c.QueryMaxSamples))
	}
	if c.CPUs != "" {
		args = append([]string{"taskset", "-c", c.CPUs}, args...)
	}
	logPath := filepath.Join(c.Dir, string(arm)+"-prometheus.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return nil, fmt.Errorf("start %s: %w", args[0], err)
	}
	p := &Process{Arm: arm, URL: "http://" + addr, DataDir: dataDir, LogPath: logPath, cmd: cmd, exited: make(chan error, 1)}
	go func() { p.exited <- cmd.Wait(); logFile.Close() }()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-p.exited:
			p.exited <- err
			return nil, fmt.Errorf("arm %s: Prometheus exited before ready (%v); log tail:\n%s", arm, err, logTail(logPath, 15))
		case <-ctx.Done():
			p.Stop()
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		resp, err := http.Get(p.URL + "/-/ready")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return p, nil
			}
		}
	}
	p.Stop()
	return nil, fmt.Errorf("arm %s: Prometheus not ready after 60s; log %s", arm, logPath)
}

// Stop terminates the process (taskset execs it, so the signal reaches
// Prometheus) and waits for it to exit.
func (p *Process) Stop() {
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-p.exited:
		p.exited <- err
	case <-time.After(30 * time.Second):
		_ = p.cmd.Process.Kill()
		p.exited <- <-p.exited
	}
}

func logTail(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return err.Error()
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// preloadBatchSamples is how many flow samples one preload remote-write
// request carries: Prometheus's default queue_config.max_samples_per_send.
const preloadBatchSamples = 2000

// shardedWriter sends one batch as up to len(writers) concurrent remote-write
// requests, like Prometheus's remote-write shards. It splits the batch by
// source IP, so a series always goes to the same writer, and returns after
// every request of the batch is done, so a series' samples arrive in time
// order.
type shardedWriter struct {
	writers []*pcapanomaly.RemoteWriter
}

func newShardedWriter(url string, mode pcapanomaly.LabelMode, n int) *shardedWriter {
	s := &shardedWriter{writers: make([]*pcapanomaly.RemoteWriter, max(n, 1))}
	for i := range s.writers {
		s.writers[i] = pcapanomaly.NewRemoteWriter(url, mode)
	}
	return s
}

// Write sends ds and returns how many samples were accepted.
func (s *shardedWriter) Write(ctx context.Context, ds []pcapanomaly.FlowDelta) (uint64, error) {
	if len(s.writers) == 1 {
		before := s.writers[0].Stats.AcceptedSamples
		err := s.writers[0].Write(ctx, ds)
		return s.writers[0].Stats.AcceptedSamples - before, err
	}
	parts := make([][]pcapanomaly.FlowDelta, len(s.writers))
	for _, d := range ds {
		i := shardOf(d.Key.SourceIP, len(parts))
		parts[i] = append(parts[i], d)
	}
	accepted := make([]uint64, len(parts))
	errs := make([]error, len(parts))
	var wg sync.WaitGroup
	for i, part := range parts {
		if len(part) == 0 {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := s.writers[i]
			before := w.Stats.AcceptedSamples
			errs[i] = w.Write(ctx, part)
			accepted[i] = w.Stats.AcceptedSamples - before
		}()
	}
	wg.Wait()
	var total uint64
	for _, a := range accepted {
		total += a
	}
	for _, err := range errs {
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func shardOf(sourceIP string, n int) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(sourceIP))
	return int(h.Sum32() % uint32(n))
}

// RunConfig is one arm's preload + live run over a trace.
type RunConfig struct {
	Trace     Trace
	Flush     time.Duration
	LiveStart time.Time // trace time the live phase starts (window boundary)
	// Schedules are the live queries per range W, trace time. Each range's
	// queries run in their own loop, like one recording-rule group per W:
	// a slow query delays only later queries over the same range.
	Schedules []RangeSchedule
	Speedup   float64
	Window    time.Duration
	// Theta is the per-window threshold theta_1m: each query over W asks
	// for every source above Theta x W/Window (P6, ThresholdQuery).
	Theta float64
	Mode  pcapanomaly.LabelMode
	// WriteConcurrency is how many remote-write requests run at once (at
	// least 1); see shardedWriter.
	WriteConcurrency int
	// AfterPreload runs once preload ingestion is done, before the live clock
	// starts (e.g. to sample RSS).
	AfterPreload func()
	// PreloadOnly stops the run after the preload phase: no live phase and
	// no queries (the exact arm's ingest-throughput baseline).
	PreloadOnly bool
}

// maxIngestWait bounds how long a live query waits for its window's last
// samples (waitIngested).
const maxIngestWait = 10 * time.Second

// errPreloadDone stops the trace walk of a PreloadOnly run.
var errPreloadDone = errors.New("preload done")

// Ingest is one arm's ingestion measurement.
type Ingest struct {
	PreloadSamples, LiveSamples uint64 // accepted remote-write samples
	PreloadWall, PreloadWrite   time.Duration
	LiveWall, LiveWrite         time.Duration
}

// PreloadSamplesPerSecond is the ingest throughput: preload samples (sent as
// fast as possible) over the time spent inside remote-write requests.
func (in Ingest) PreloadSamplesPerSecond() float64 {
	if in.PreloadWrite <= 0 {
		return 0
	}
	return float64(in.PreloadSamples) / in.PreloadWrite.Seconds()
}

// LiveQuery is one query issued while live ingestion runs.
type LiveQuery struct {
	Trace     time.Time     // trace time the query was issued for (its schedule slot)
	Eval      time.Time     // evaluation timestamp, trace time: EvalTime(Trace); query time= is Eval+Shift
	Range     time.Duration // query range W
	Wall      time.Time     // when the request was sent
	Latency   time.Duration
	Answer    pcapanomaly.PrometheusTopKAnswer
	Info      CacheInfo
	IngestLag time.Duration // trace time due at Wall (at most the trace end) minus the newest ingested trace time
	Late      time.Duration // Wall minus when the query was due: a range's query loop runs behind when its queries take longer than the slot interval
	Memory    SketchMemory  // /metrics scraped right after the query
}

// ArmRun is the outcome of Run.
type ArmRun struct {
	Shift   time.Duration // added to trace time for every sample and query
	Ingest  Ingest
	Queries []LiveQuery
}

// Run replays the trace into p in two phases. Preload sends trace time
// [start, LiveStart) through remote write as fast as possible, so both the
// TSDB and the sketch cache fill through the normal append path. Live sends
// the rest paced to the wall clock (Speedup), while a concurrent loop queries
// p at every scheduled trace timestamp when it falls due. Trace time is
// shifted by a whole number of windows so LiveStart is about the wall-clock
// time the arm starts (see TimeShift for -speedup > 1).
func Run(ctx context.Context, p *Process, c RunConfig) (ArmRun, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	run := ArmRun{Shift: TimeShift(time.Now(), c.LiveStart, c.Trace.End.Sub(c.LiveStart), c.Speedup, c.Window)}
	writer := newShardedWriter(p.URL, c.Mode, c.WriteConcurrency)
	preloadBatch := preloadBatchSamples * len(writer.writers)
	var newest atomic.Int64 // newest ingested trace time, Unix ns
	paced := make(chan Pacing, 1)

	var wg sync.WaitGroup
	var queryErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		run.Queries, queryErr = queryLoop(ctx, p.URL, c, run.Shift, paced, &newest)
		if queryErr != nil {
			cancel()
		}
	}()

	// One sender goroutine writes the batches in order while the trace is
	// still being parsed, so parsing and remote write overlap and a series'
	// samples still arrive in time order. It alone updates run.Ingest's
	// sample and write-time counters until a drain returns.
	type writeJob struct {
		ds    []pcapanomaly.FlowDelta
		live  bool
		drain chan struct{}
	}
	jobs := make(chan writeJob, 2)
	var sendErr error
	var sender sync.WaitGroup
	sender.Add(1)
	go func() {
		defer sender.Done()
		for j := range jobs {
			if j.drain != nil {
				close(j.drain)
				continue
			}
			if sendErr != nil {
				continue
			}
			samples, spent := &run.Ingest.PreloadSamples, &run.Ingest.PreloadWrite
			if j.live {
				samples, spent = &run.Ingest.LiveSamples, &run.Ingest.LiveWrite
			}
			t0 := time.Now()
			accepted, err := writer.Write(ctx, j.ds)
			*spent += time.Since(t0)
			*samples += accepted
			if err != nil {
				sendErr = err
				cancel()
				continue
			}
			newest.Store(j.ds[len(j.ds)-1].Timestamp.Add(-run.Shift).UnixNano())
		}
	}()
	enqueue := func(j writeJob) error {
		select {
		case jobs <- j:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	// drain waits until every batch enqueued so far is written.
	drain := func() error {
		done := make(chan struct{})
		if err := enqueue(writeJob{drain: done}); err != nil {
			return err
		}
		select {
		case <-done:
			return sendErr
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	agg := pcapanomaly.NewFlowAggregator(c.Flush)
	var batch []pcapanomaly.FlowDelta
	var pacing Pacing
	live := false
	started := time.Now()
	startLive := func() error {
		if len(batch) > 0 {
			if err := enqueue(writeJob{ds: batch}); err != nil {
				return err
			}
			batch = nil
		}
		if err := drain(); err != nil {
			return err
		}
		run.Ingest.PreloadWall = time.Since(started)
		if c.AfterPreload != nil {
			c.AfterPreload()
		}
		if c.PreloadOnly {
			return errPreloadDone
		}
		live = true
		pacing = Pacing{TraceStart: c.LiveStart, WallStart: time.Now(), Speedup: c.Speedup}
		paced <- pacing
		return nil
	}
	// emit handles one completed flush interval. Its samples are stamped at
	// the interval's end, so an interval ending at or before LiveStart holds
	// only preload packets.
	emit := func(ds []pcapanomaly.FlowDelta) error {
		if len(ds) == 0 {
			return nil
		}
		end := ds[0].Timestamp.Add(-run.Shift)
		if !live && end.After(c.LiveStart) {
			if err := startLive(); err != nil {
				return err
			}
		}
		if !live {
			// A preload batch never spans two sketch windows: its requests
			// run concurrently, and a request carrying the next window's
			// samples could close the window before another request's
			// samples of it arrive, which the cache drops as late.
			if len(batch) > 0 && windowOf(batch[0].Timestamp, c.Window) != windowOf(ds[0].Timestamp, c.Window) {
				if err := enqueue(writeJob{ds: batch}); err != nil {
					return err
				}
				batch = nil
			}
			batch = append(batch, ds...)
			if len(batch) >= preloadBatch {
				err := enqueue(writeJob{ds: batch})
				batch = nil
				return err
			}
			return nil
		}
		if err := sleepUntil(ctx, pacing.WallAt(end)); err != nil {
			return err
		}
		return enqueue(writeJob{ds: ds, live: true})
	}
	_, err := WalkTrace(c.Trace.Paths, c.Flush, c.Trace.End.Sub(c.Trace.Start), func(e pcapanomaly.Event) error {
		e.Timestamp = e.Timestamp.Add(run.Shift)
		return emit(agg.Add(e))
	})
	if err == nil {
		err = emit(agg.Flush())
	}
	if err == nil && !live {
		err = fmt.Errorf("trace [%s, %s) ends before the live phase starts at %s", c.Trace.Start, c.Trace.End, c.LiveStart)
	}
	if err == nil {
		err = drain()
	}
	if live {
		run.Ingest.LiveWall = time.Since(pacing.WallStart)
	}
	if err != nil {
		cancel()
	}
	close(jobs)
	sender.Wait()
	wg.Wait()
	if errors.Is(err, errPreloadDone) {
		err = nil
	}
	switch {
	case queryErr != nil:
		return run, queryErr
	case sendErr != nil:
		return run, sendErr
	}
	return run, err
}

// queryLoop runs one loop per range schedule once the live phase starts and
// returns every query, ordered by slot and then range.
func queryLoop(ctx context.Context, url string, c RunConfig, shift time.Duration, paced <-chan Pacing, newest *atomic.Int64) ([]LiveQuery, error) {
	var pacing Pacing
	select {
	case pacing = <-paced:
	case <-ctx.Done():
		return nil, nil
	}
	outs := make([][]LiveQuery, len(c.Schedules))
	errs := make([]error, len(c.Schedules))
	var wg sync.WaitGroup
	for i, rs := range c.Schedules {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i], errs[i] = rangeQueryLoop(ctx, url, c, rs, shift, pacing, newest)
		}()
	}
	wg.Wait()
	var out []LiveQuery
	for _, o := range outs {
		out = append(out, o...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Trace.Equal(out[j].Trace) {
			return out[i].Trace.Before(out[j].Trace)
		}
		return out[i].Range < out[j].Range
	})
	for _, err := range errs {
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

func rangeQueryLoop(ctx context.Context, url string, c RunConfig, rs RangeSchedule, shift time.Duration, pacing Pacing, newest *atomic.Int64) ([]LiveQuery, error) {
	out := make([]LiveQuery, 0, len(rs.Slots))
	for _, t := range rs.Slots {
		if err := sleepUntil(ctx, pacing.WallAt(t)); err != nil {
			return out, nil // replay ended early; its error is reported
		}
		eval := EvalTime(t, c.Window)
		// Like a recording rule's query offset: evaluate only once the
		// samples stamped at the evaluation time are written. A query sent
		// the moment its boundary is due races the window's last flush
		// interval and misses its mass (about 100 ms of a heavy source's
		// bytes), which biases the measured error low.
		if err := waitIngested(ctx, newest, eval, c.Trace.End); err != nil {
			return out, nil
		}
		q := LiveQuery{Trace: t, Eval: eval, Range: rs.Range, Wall: time.Now()}
		q.Late = q.Wall.Sub(pacing.WallAt(t))
		due := pacing.TraceAt(q.Wall)
		if due.After(c.Trace.End) {
			due = c.Trace.End
		}
		q.IngestLag = due.Sub(time.Unix(0, newest.Load()))
		answer, latency, err := pcapanomaly.QueryPrometheusVector(ctx, url, pcapanomaly.ThresholdQuery(c.Mode.MetricName(), c.Mode.KeyLabel(), ThetaW(c.Theta, rs.Range, c.Window), rs.Range), c.Mode.KeyLabel(), q.Eval.Add(shift))
		if err != nil {
			if ctx.Err() != nil {
				return out, nil
			}
			return out, fmt.Errorf("live query over %s at trace time %s: %w", rs.Range, t.Format(time.RFC3339Nano), err)
		}
		SortTopK(answer.TopK)
		q.Latency, q.Answer, q.Info = latency, answer, ParseCacheInfo(answer.Infos)
		q.Memory, _ = ScrapeSketchMemory(ctx, url) // a failed scrape leaves the columns empty
		out = append(out, q)
	}
	return out, nil
}

func sleepUntil(ctx context.Context, t time.Time) error {
	d := time.Until(t)
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// RangeEval is one query: its evaluation timestamp (trace time) and range.
type RangeEval struct {
	Eval  time.Time
	Range time.Duration
}

// QueryAt re-queries p at every given evaluation timestamp and range (trace
// time, shifted), e.g. the exact arm after its live ingestion completed, for
// ground truth. Up to concurrency queries run at once (at least 1); nothing
// is ingested any more, so they measure nothing but the answers.
func QueryAt(ctx context.Context, url string, mode pcapanomaly.LabelMode, theta float64, window, shift time.Duration, evals []RangeEval, concurrency int) (map[RangeEval][]pcapanomaly.PrometheusTopK, error) {
	answers := make([][]pcapanomaly.PrometheusTopK, len(evals))
	errs := make([]error, len(evals))
	next := make(chan int)
	var wg sync.WaitGroup
	for range max(concurrency, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				e := evals[i]
				a, _, err := pcapanomaly.QueryPrometheusVector(ctx, url, pcapanomaly.ThresholdQuery(mode.MetricName(), mode.KeyLabel(), ThetaW(theta, e.Range, window), e.Range), mode.KeyLabel(), e.Eval.Add(shift))
				if err != nil {
					err = fmt.Errorf("re-query over %s at %s: %w", e.Range, e.Eval.Format(time.RFC3339), err)
				}
				SortTopK(a.TopK)
				answers[i], errs[i] = a.TopK, err
			}
		}()
	}
	for i := range evals {
		next <- i
	}
	close(next)
	wg.Wait()
	out := make(map[RangeEval][]pcapanomaly.PrometheusTopK, len(evals))
	for i, e := range evals {
		if errs[i] != nil {
			return nil, errs[i]
		}
		out[e] = answers[i]
	}
	return out, nil
}

// RangeEvals lists the distinct (EvalTime, range) pairs of the schedules.
func RangeEvals(schedules []RangeSchedule, window time.Duration) []RangeEval {
	var out []RangeEval
	for _, rs := range schedules {
		for _, e := range EvalTimes(rs.Slots, window) {
			out = append(out, RangeEval{Eval: e, Range: rs.Range})
		}
	}
	return out
}

// SortTopK orders an answer best first (larger value, then the smaller
// key): the HTTP API returns a topk vector in no particular order, and the
// rank columns and answer hashes read it by position.
func SortTopK(topk []pcapanomaly.PrometheusTopK) {
	sort.Slice(topk, func(i, j int) bool {
		if topk[i].Bytes != topk[j].Bytes {
			return topk[i].Bytes > topk[j].Bytes
		}
		return topk[i].SourceIP < topk[j].SourceIP
	})
}

// waitIngested waits until the newest ingested trace time is at least t,
// for at most maxIngestWait; it does not wait at or past the trace end,
// where the last flush interval may end before t.
func waitIngested(ctx context.Context, newest *atomic.Int64, t, traceEnd time.Time) error {
	deadline := time.Now().Add(maxIngestWait)
	for newest.Load() < t.UnixNano() && t.Before(traceEnd) && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	return nil
}

// windowOf is the sketch window (kW, (k+1)W] holding a sample stamped t.
func windowOf(t time.Time, window time.Duration) int64 {
	return floorDiv(t.UnixNano()-1, int64(window))
}

// ThetaW is the threshold of a query over w: theta_1m x w / window.
func ThetaW(theta float64, w, window time.Duration) float64 {
	return theta * float64(w/window)
}
