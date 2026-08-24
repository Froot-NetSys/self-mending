// Package scream adapts SCREAM's heavy-hitter accuracy feedback to
// self-mending's tumbling-window experiment.
//
// This is intentionally a per-series baseline, not SCREAM's network-wide
// resource manager. Each series owns a WindowPolicy and uses the SCREAM
// Equation 5 precision estimate from its just-closed window to choose only its
// own next window's sketch width. There is no global capacity, admission,
// dropping, or transfer of memory between series.
//
// EstimateHHPrecision implements the single-switch HH estimator from paper
// Section 5, Equation 5. CountMinSketch supplies the fixed-width sketch and
// per-row counters needed by that estimator. WindowPolicy retains the
// rich/poor history and adaptive step sizes for exactly one series.
//
// Merge is retained as a utility for differently-sized sketches, but is not
// part of the per-series window-sizing feedback path.
//
// Reference: Masoud Moshref, Minlan Yu, Ramesh Govindan, Amin Vahdat.
// "SCREAM: Sketch Resource Allocation for Software-defined Measurement."
// CoNEXT 2015. https://dl.acm.org/doi/10.1145/2716281.2836099
package scream
