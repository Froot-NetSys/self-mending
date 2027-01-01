package sketchcache

// benchSnapshot runs the locked part of a topk query once.
func benchSnapshot(i *topkIndex, b *topkBucket, id string, mint, maxt int64) {
	view, _, _, ok, err := i.snapshotRange(b, id, mint, maxt)
	if err != nil || !ok {
		panic("snapshotRange declined")
	}
	view.release()
}
