package pcapanomaly

import (
	"reflect"
	"testing"
	"time"
)

func TestScoreTopK(t *testing.T) {
	a := ScoreTopK([]SketchTopK{{"a", 90}, {"x", 5}}, []SourceBytes{{"a", 100}, {"b", 50}})
	if a.Precision != .5 || a.Recall != .5 || a.MeanAbsoluteError != 30 {
		t.Fatalf("%+v", a)
	}
}

func TestExactOracleSampleKeysDeterministicAndInRange(t *testing.T) {
	o := NewExactOracle(time.Second)
	for i, key := range []string{"a", "b", "c", "d"} {
		o.Add(Event{Timestamp: time.Unix(0, int64(i)*100_000_000), SourceIP: key, Bytes: uint64(i + 1)})
	}
	start, end := time.Unix(0, 0), time.Unix(1, 0)
	a := o.SampleKeys(3, 7, start, end)
	b := o.SampleKeys(3, 7, start, end)
	if !reflect.DeepEqual(a, b) || len(a) != 3 {
		t.Fatalf("samples: %v and %v; want identical length 3", a, b)
	}
	counts := o.Counts(a, start, end)
	for i, got := range counts {
		if got.SourceIP != a[i] || got.Bytes == 0 {
			t.Fatalf("Counts[%d] = %+v for sampled key %q", i, got, a[i])
		}
	}
}
