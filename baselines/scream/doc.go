// Package scream is a baseline implementation of SCREAM (SketCh REsource
// Allocation for Measurement), used as a comparison point for self-mending's
// own evaluation: "adjusting sketch size" from *cross-task* accuracy
// estimation, rather than self-mending's own per-window self-error signal.
//
// Reference: Masoud Moshref, Minlan Yu, Ramesh Govindan, Amin Vahdat.
// "SCREAM: Sketch Resource Allocation for Software-defined Measurement."
// CoNEXT 2015. http://minlanyu.seas.harvard.edu/writeup/conext15.pdf
//
// # What this package implements, and from where
//
// SCREAM has two components (paper Figure 2): a per-task accuracy
// estimator, and a dynamic resource allocator that SCREAM states it
// reuses, deliberately unmodified, from the authors' own prior work DREAM
// [Moshref et al., DREAM, SIGCOMM'14]. Both are implemented here:
//
//   - accuracy.go: the heavy-hitter accuracy (precision) estimator from
//     paper §5 -- Equations 2-4. It estimates, for each detected item,
//     the probability its real count exceeds the task's threshold, using
//     only counters the sketch already has (no ground truth, no a priori
//     traffic model). This package implements the per-row bound of
//     Equation 4, one refinement past the paper's own "strawman"
//     (Equation 3): it separates each row's collision error instead of
//     using the sketch's single combined (min) estimate, which the paper
//     shows is necessary for the estimate to be usable at all under
//     skewed traffic (Figure 9). The further refinement in Equation 5 --
//     additionally subtracting the traffic already attributed to other
//     detected heavy hitters that collide on the same counter -- needs
//     each task to track its whole detected set and their pairwise
//     collisions; it is not implemented here. See accuracy.go's own doc
//     for what that leaves on the table.
//
//   - allocator.go: the rich/poor/middle, adaptively-stepped resource
//     allocator (paper §3, "Dynamic resource allocation"). Every epoch,
//     a task whose accuracy estimate is below its bound ("poor") is
//     given more resources, taken from tasks well above their bound
//     ("rich"); the step size for each task adapts multiplicatively so
//     convergence is fast without oscillating (paper's own words). This
//     package's Allocator is a deliberately-simplified, from-scratch
//     re-derivation of that behavior -- not a port of DREAM's own Java
//     implementation, which offers nine interchangeable step-size
//     policies and six resource-distribution policies as an experimental
//     testbed (github.com/USC-NSL/SCREAM, .../resourceallocation/dream/).
//     This package fixes one policy from each: MIMD-style step doubling
//     (mirroring MIMDStepUpdater.java) and priority-ordered rich-to-poor
//     transfer (mirroring PriorityResourceDistributor.java), plus simple
//     headroom-based admission control and a poor-streak drop policy --
//     enough to reproduce the paper's *qualitative* claims (§3: "achieves
//     fast but stable convergence," "admission control... rejects new
//     tasks when necessary," "may drop tasks") as a controlled baseline,
//     without reproducing DREAM's full policy-selection generality, which
//     the papers do not specify a single "the" choice from and which a
//     baseline for comparison does not need.
//
//   - cms.go: a standard Count-Min Sketch (paper §2: d pairwise-
//     independent hash functions over a w-column array; estimate = min
//     over rows). Deliberately not self-mending's own CountMinSketch --
//     this package's whole purpose is to be a *different* system to
//     compare against, so it does not share self-mending's adaptive
//     expandable-index machinery (cms.go's own CountMinSketch in the
//     repo root), which is specific to how self-mending grows a sketch
//     without invalidating already-inserted cells. SCREAM instead
//     resizes by allocating a fresh sketch at the new width (paper §3:
//     "tasks update sketch parameters based on the number of assigned
//     counters and re-configure switches").
//
//   - merge.go: merging same-key counters from multiple differently-
//     sized per-switch sketches at the controller (paper §3 "Multiple
//     switches" and §4 "Multiple switches", Figure 4): each switch's own
//     Count-Min estimate for a key is already a valid upper bound on
//     that switch's contribution, so summing the per-switch estimates
//     is a valid, never-undershooting bound on the cross-switch total,
//     and needs no coordination between switches' widths at all. The
//     paper claims a tighter bound by reducing at the level of
//     individual hash rows across switches before summing, rather than
//     reducing each switch to its own estimate first; that formula's
//     exact form could not be reliably reconstructed from Figure 4's
//     diagram for this port (see merge.go's own doc for what was tried
//     and why it was backed out), so this package implements the
//     simpler, verified-correct per-switch-estimate sum instead, with
//     tightening it to the paper's stated best case left as follow-up
//     work. This package does not implement the hierarchical-heavy-hitter
//     or super-source/destination task types
//     (paper §4's HHH and SSD algorithms) -- those are tree-structured
//     and distinct-counting extensions on top of the same underlying
//     merge and estimation primitives; only the base HH task type and
//     the resource allocator (this evaluation's actual point of
//     comparison, per the "adjusting sketch size" category) are in
//     scope here.
package scream
