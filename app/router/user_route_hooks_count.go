//go:build xray_testhooks

package router

import "sync/atomic"

const userRouteHooksEnabled = true

type userRouteTestWork struct {
	Passes, Rules, BucketLookups, AttributeBuckets, LandingBuckets, EmptyBuckets uint64
	LegacyGroups, CompileSorts, CompileComparisons, CompileAdjacent              uint64
}

var userRouteWork struct {
	passes, rules, buckets, attrBuckets, landingBuckets, emptyBuckets atomic.Uint64
	legacyGroups, sorts, comparisons, adjacent                        atomic.Uint64
}

func resetUserRouteTestWork() {
	userRouteWork.passes.Store(0)
	userRouteWork.rules.Store(0)
	userRouteWork.buckets.Store(0)
	userRouteWork.attrBuckets.Store(0)
	userRouteWork.landingBuckets.Store(0)
	userRouteWork.emptyBuckets.Store(0)
	userRouteWork.legacyGroups.Store(0)
	userRouteWork.sorts.Store(0)
	userRouteWork.comparisons.Store(0)
	userRouteWork.adjacent.Store(0)
}

func readUserRouteTestWork() userRouteTestWork {
	return userRouteTestWork{
		Passes: userRouteWork.passes.Load(), Rules: userRouteWork.rules.Load(),
		BucketLookups: userRouteWork.buckets.Load(), AttributeBuckets: userRouteWork.attrBuckets.Load(),
		LandingBuckets: userRouteWork.landingBuckets.Load(), EmptyBuckets: userRouteWork.emptyBuckets.Load(),
		LegacyGroups: userRouteWork.legacyGroups.Load(), CompileSorts: userRouteWork.sorts.Load(),
		CompileComparisons: userRouteWork.comparisons.Load(), CompileAdjacent: userRouteWork.adjacent.Load(),
	}
}

func hookUserRoutePass() { userRouteWork.passes.Add(1) }
func hookUserRouteRule() { userRouteWork.rules.Add(1) }
func hookUserRouteBucket(key string, size int) {
	userRouteWork.buckets.Add(1)
	if key == "" {
		userRouteWork.attrBuckets.Add(1)
	} else {
		userRouteWork.landingBuckets.Add(1)
	}
	if size == 0 {
		userRouteWork.emptyBuckets.Add(1)
	}
}

func hookUserRouteLegacyGroup()       { userRouteWork.legacyGroups.Add(1) }
func hookUserRouteCompileSort()       { userRouteWork.sorts.Add(1) }
func hookUserRouteCompileComparison() { userRouteWork.comparisons.Add(1) }
func hookUserRouteCompileAdjacent()   { userRouteWork.adjacent.Add(1) }
