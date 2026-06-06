// Package labels provides a minimal time-series label-set identity, mirroring
// the labels.Labels type that promsketch borrows from Prometheus. A time series
// is identified by its (sorted) set of name/value label pairs; the series index
// (see the parent self_mending package) buckets series by the 64-bit Hash of
// that set and disambiguates hash collisions via Equal.
//
// This is intentionally a small, self-contained subset of the Prometheus labels
// package: only what the indexing structure and the Prometheus engine need to
// identify, hash and compare series.
package labels

import (
	"sort"
	"strings"

	"github.com/twmb/murmur3"
)

// sep is the byte placed between names and values when serializing a label set
// for hashing. It is a value that cannot appear in a label name or value, so
// distinct label sets cannot collide by serialization alone.
const sep = '\xff'

// Label is a single name/value pair.
type Label struct {
	Name  string
	Value string
}

// Labels is a sorted set of label pairs identifying a time series.
type Labels []Label

// FromStrings constructs a Labels from alternating name/value strings
// (name0, value0, name1, value1, ...). The result is sorted by name so that
// label sets built from the same pairs in any order hash and compare equal.
// It panics if given an odd number of strings, matching Prometheus.
func FromStrings(ss ...string) Labels {
	if len(ss)%2 != 0 {
		panic("labels.FromStrings: odd number of strings")
	}
	ls := make(Labels, 0, len(ss)/2)
	for i := 0; i < len(ss); i += 2 {
		ls = append(ls, Label{Name: ss[i], Value: ss[i+1]})
	}
	sort.Sort(ls)
	return ls
}

// Len, Less and Swap implement sort.Interface, ordering by label name.
func (ls Labels) Len() int           { return len(ls) }
func (ls Labels) Less(i, j int) bool { return ls[i].Name < ls[j].Name }
func (ls Labels) Swap(i, j int)      { ls[i], ls[j] = ls[j], ls[i] }

// Hash returns a 64-bit hash of the label set, used as the primary bucket key
// in the series index. Equal label sets always produce the same hash.
func (ls Labels) Hash() uint64 {
	b := make([]byte, 0, 1024)
	for _, l := range ls {
		b = append(b, l.Name...)
		b = append(b, sep)
		b = append(b, l.Value...)
		b = append(b, sep)
	}
	return murmur3.Sum64(b)
}

// String renders the label set as {name="value", ...}, used as a stable,
// human-readable series key (e.g. for the per-window sketch key function).
func (ls Labels) String() string {
	var b strings.Builder
	b.WriteByte('{')
	for i, l := range ls {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(l.Name)
		b.WriteString(`="`)
		b.WriteString(l.Value)
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

// Equal reports whether two label sets are identical. The index uses it to
// confirm a hash bucket hit is a true match (not a collision).
func Equal(a, b Labels) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Value != b[i].Value {
			return false
		}
	}
	return true
}

// Get returns the value of the label with the given name, or "" if absent.
func (ls Labels) Get(name string) string {
	for _, l := range ls {
		if l.Name == name {
			return l.Value
		}
	}
	return ""
}
