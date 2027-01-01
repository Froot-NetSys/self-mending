package trace

import "testing"

func TestWindowIndexAndRange(t *testing.T) {
	cases := []struct {
		t, window, want int64
	}{
		{0, 100, 0},
		{99, 100, 0},
		{100, 100, 1},
		{-1, 100, -1},
		{-100, 100, -1},
		{-101, 100, -2},
	}
	for _, c := range cases {
		if got := WindowIndex(c.t, c.window); got != c.want {
			t.Errorf("WindowIndex(%d, %d) = %d, want %d", c.t, c.window, got, c.want)
		}
	}
	start, end := WindowRange(3, 100)
	if start != 300 || end != 400 {
		t.Errorf("WindowRange(3, 100) = (%d, %d), want (300, 400)", start, end)
	}
}

func TestTrueCountsAndTopK(t *testing.T) {
	tr := &Trace{Series: map[string][]Sample{
		"s1": {
			{T: 0, Value: 1},
			{T: 10, Value: 1},
			{T: 20, Value: 2},
			{T: 30, Value: 1},
			{T: 40, Value: 3},
			{T: 100, Value: 9}, // outside [0,50)
		},
	}}

	counts := tr.TrueCounts("s1", 0, 50)
	want := map[float64]uint64{1: 3, 2: 1, 3: 1}
	if len(counts) != len(want) {
		t.Fatalf("TrueCounts = %v, want %v", counts, want)
	}
	for v, c := range want {
		if counts[v] != c {
			t.Errorf("TrueCounts[%v] = %d, want %d", v, counts[v], c)
		}
	}

	top := tr.TrueTopK("s1", 2, 0, 50)
	if len(top) != 2 || top[0].Value != 1 || top[0].Count != 3 {
		t.Fatalf("TrueTopK = %v, want [{1 3} ...]", top)
	}

	// Empty range.
	if c := tr.TrueCounts("s1", 1000, 2000); len(c) != 0 {
		t.Errorf("TrueCounts on empty range = %v, want empty", c)
	}
	// Unknown series.
	if c := tr.TrueCounts("nope", 0, 50); len(c) != 0 {
		t.Errorf("TrueCounts on unknown series = %v, want empty", c)
	}
}

func TestSeriesIDsSorted(t *testing.T) {
	tr := &Trace{Series: map[string][]Sample{"c": nil, "a": nil, "b": nil}}
	got := tr.SeriesIDs()
	want := []string{"a", "b", "c"}
	if len(got) != 3 {
		t.Fatalf("SeriesIDs = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("SeriesIDs = %v, want %v", got, want)
		}
	}
}
