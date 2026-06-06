//go:build race

package self_mending

// raceEnabled reports whether the race detector is active. Allocation counts
// (testing.AllocsPerRun) are unreliable under -race because the instrumentation
// itself allocates, so alloc-sensitive tests skip when this is true.
const raceEnabled = true
