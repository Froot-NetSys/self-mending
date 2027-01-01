package policy

import (
	"testing"

	sm "github.com/froot-netsys/self-mending"
)

func TestRelativeErrorController(t *testing.T) {
	c := NewRelativeErrorController(0.01, 0.25, 4)
	for _, tc := range []struct {
		name string
		in   sm.WindowStats
		want int
	}{
		{"at target", sm.WindowStats{Col: 100, Samples: 1000, WeightedAvgEWMAUnseenError: 10}, 100},
		{"twice target", sm.WindowStats{Col: 100, Samples: 1000, WeightedAvgEWMAUnseenError: 20}, 200},
		{"minimum factor", sm.WindowStats{Col: 100, Samples: 1000, WeightedAvgEWMAUnseenError: 1}, 25},
		{"maximum factor", sm.WindowStats{Col: 100, Samples: 1000, WeightedAvgEWMAUnseenError: 100}, 400},
		{"empty holds", sm.WindowStats{Col: 100}, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.NextCol(tc.in); got != tc.want {
				t.Fatalf("NextCol() = %d, want %d", got, tc.want)
			}
		})
	}
}
