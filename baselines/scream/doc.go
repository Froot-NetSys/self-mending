// Package scream adapts SCREAM's single-switch heavy-hitter accuracy feedback
// to the same per-series tumbling-window lifecycle used by self-mending.
//
// This is intentionally a per-series baseline, not SCREAM's network-wide
// resource manager. Each series owns a WindowPolicy and uses the SCREAM
// Equation 5 precision estimate from its just-closed window to choose only its
// own next window's sketch width. TumblingWindowManager constructs a separate
// WindowPolicy for every series. There is no global capacity, admission,
// dropping, or transfer of memory between series.
//
// EstimateHHPrecision implements the single-switch HH estimator from paper
// Section 5, Equation 5. CountMinSketch supplies the fixed-width sketch and
// per-row counters needed by that estimator. Each window retains an exact
// candidate set because a CMS cannot enumerate the complete detected HH set
// required by Equation 5. A key enters the set when its estimate crosses the
// threshold on update, matching the authors' implementation. That set is
// auxiliary memory and must be reported separately in evaluations.
// WindowPolicy retains the rich/poor history and adaptive step sizes for
// exactly one series.
//
// Merge is retained as a utility for differently-sized sketches, but is not
// part of the per-series window-sizing feedback path.
//
// Reference: Masoud Moshref, Minlan Yu, Ramesh Govindan, Amin Vahdat.
// "SCREAM: Sketch Resource Allocation for Software-defined Measurement."
// CoNEXT 2015. https://dl.acm.org/doi/10.1145/2716281.2836099
package scream
