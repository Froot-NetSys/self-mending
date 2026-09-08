// Package imc21 implements the posterior Count-Min Sketch error
// estimator from Chen et al., "Precise Error Estimation for Sketch-based Flow
// Measurement" (IMC 2021).
//
// The estimator is deliberately batch-oriented: after a sketch (or a set of
// compatible window sketches) has been populated, it scans one complete
// counter row and reports the paper's confidence bound. It does not adapt the
// sketch width and it does not provide an insertion-time signal.
package imc21
