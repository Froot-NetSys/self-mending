package self_mending

import "testing"

type adjustmentProbeTotals struct {
	relativeSum float64
	samples     uint64
	insertions  uint64
}

type adjustmentCheckpoint []adjustmentProbeTotals

type adjustmentMeasurement struct {
	scaledAvgRelative float64
	samples           uint64
}

func (c adjustmentCheckpoint) save(sketch *SelfMendingCountMinSketch) {
	for i := range c {
		c[i] = adjustmentProbeTotals{sketch.relativeUnseenSum[i], sketch.unseenSamples[i], sketch.insertedElements[i]}
	}
}

// Match ScaledAvgRelative using the probe and insertion deltas in this section.
func (c adjustmentCheckpoint) measure(sketch *SelfMendingCountMinSketch) adjustmentMeasurement {
	var result adjustmentMeasurement
	var insertions uint64
	for i, previous := range c {
		count := sketch.unseenSamples[i] - previous.samples
		weight := sketch.insertedElements[i] - previous.insertions
		result.samples += count
		insertions += weight
		if count > 0 {
			mean := (sketch.relativeUnseenSum[i] - previous.relativeSum) / float64(count)
			result.scaledAvgRelative += mean * float64(weight)
		}
	}
	if insertions > 0 {
		result.scaledAvgRelative /= float64(insertions)
	}
	return result
}

// Act on a rising error before rollover. For shrink, the larger of the two
// readings must support a layout that would actually release counter pages.
func pageSavingMidpointStep(controller alignedRelativeErrController, prefix WindowStats, recent adjustmentMeasurement) int {
	current := prefix.AlignedStep
	if prefix.Samples == 0 || recent.samples == 0 {
		return current
	}
	firstHalf := prefix.ScaledAvgRelativeUnseenError
	if firstHalf > controller.target {
		if recent.scaledAvgRelative <= 1.2*firstHalf {
			return current
		}
		prefix.ScaledAvgRelativeUnseenError = max(firstHalf, 1.2*controller.target)
		next := controller.NextStep(prefix)
		_, _, nextCells := alignedLayout(controller.row, controller.globalMinCol, next)
		if 5*nextCells < 6*prefix.Cells {
			return current
		}
		return next
	}
	prefix.ScaledAvgRelativeUnseenError = max(firstHalf, recent.scaledAvgRelative)
	if prefix.ScaledAvgRelativeUnseenError >= 0.8*controller.target {
		return current
	}
	smallest := controller.NextStep(prefix)
	pagesAt := func(cells int) int {
		return (cells/controller.numSubSketches + pageSizeFloats - 1) / pageSizeFloats
	}
	currentPages := pagesAt(prefix.Cells)
	for step := current - 1; step >= smallest; step-- {
		_, _, cells := alignedLayout(controller.row, controller.globalMinCol, step)
		if pagesAt(cells) < currentPages {
			return step
		}
	}
	return current
}

// resizeMAWIAligned changes all sub-sketches to the same aligned row step.
func resizeMAWIAligned(t *testing.T, sketch *SelfMendingCountMinSketch, target int) {
	t.Helper()
	current, aligned := sketch.alignedStep()
	if !aligned || target < 0 || target > alignedMaxStep(sketch.row, sketch.cm[0].global_min_col) {
		t.Fatalf("invalid aligned resize from step %d to %d (aligned=%v)", current, target, aligned)
	}
	if target == current {
		return
	}
	for index := range sketch.cm {
		sub := &sketch.cm[index]
		resized := *sub
		resized.alignedStep = target
		_, _, resized.n = alignedLayout(sub.row, sub.global_min_col, target)
		_, resized.col = resized.rowLayout(0)
		pages := (resized.n + pageSizeFloats - 1) >> pageShift
		if target > current {
			for len(resized.pages) < pages {
				resized.pages = append(resized.pages, pagePool.Get())
			}
			expandMAWIRows(sub, &resized)
		} else {
			foldMAWIRows(sub, &resized)
			for page := pages; page < len(sub.pages); page++ {
				pagePool.Put(sub.pages[page])
				sub.pages[page] = nil
			}
			resized.pages = sub.pages[:pages]
		}
		if used := resized.n & pageMask; used != 0 {
			clear(resized.pages[pages-1][used:])
		}
		*sub = resized
	}
	sketch.subCol = sketch.cm[0].Col()
}

func expandMAWIRows(sub, wide *CountMinSketch) {
	// Every row moves right or stays in place. Copy rightmost rows and
	// columns first so each source survives until its last child is filled.
	for row := sub.row - 1; row >= 0; row-- {
		oldBase, oldWidth := sub.rowLayout(row)
		newBase, newWidth := wide.rowLayout(row)
		if newBase == oldBase && newWidth == oldWidth {
			continue
		}
		for block := newBase + newWidth - oldWidth; block >= newBase; block -= oldWidth {
			for col := oldWidth - 1; col >= 0; col-- {
				src, dst := oldBase+col, block+col
				wide.pages[dst>>pageShift][dst&pageMask] = sub.pages[src>>pageShift][src&pageMask]
			}
		}
	}
}

func foldMAWIRows(sub, narrow *CountMinSketch) {
	for row := range sub.row {
		oldBase, oldWidth := sub.rowLayout(row)
		newBase, newWidth := narrow.rowLayout(row)
		// Row bases only move left. Reading all descendants of each column
		// before its write leaves the remaining columns' sources intact.
		for col := range newWidth {
			source := oldBase + col
			value := sub.pages[source>>pageShift][source&pageMask]
			for child := col + newWidth; child < oldWidth; child += newWidth {
				index := oldBase + child
				value = max(value, sub.pages[index>>pageShift][index&pageMask])
			}
			dest := newBase + col
			narrow.pages[dest>>pageShift][dest&pageMask] = value
		}
	}
}
