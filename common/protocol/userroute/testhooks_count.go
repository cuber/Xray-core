//go:build xray_testhooks

package userroute

import (
	"strings"
	"sync/atomic"
)

const testHooksEnabled = true

// Count logical search ranges, not SIMD loads or instruction comparisons.
func indexByte(s string, c byte, site searchSite) int {
	i := strings.IndexByte(s, c)
	hookIndex(site, s, i, false)
	return i
}

func lastIndexByte(s string, c byte, site searchSite) int {
	i := strings.LastIndexByte(s, c)
	hookIndex(site, s, i, true)
	return i
}

func compareTokens(a, b string, key bool) int {
	n := strings.Compare(a, b)
	hookOrder(a, b, key)
	return n
}

// TestWork is present only in explicitly tagged test binaries. No identity or
// principal is retained. Callers reset/snapshot only around quiescent workloads.
type TestWork struct {
	Recognitions, Parses, ValidationScans, ViewScans uint64
	SearchCalls, SearchBytes, TokenBytes             uint64
	KeyOrders, ValueOrders, OrderBytes               uint64
	FactWrites, Memberships, TupleComparisons        uint64
	GroupVisits, PredicateVisits                     uint64
	Search                                           [searchSiteCount]TestSearchWork
}

type TestSearchWork struct {
	Calls, LogicalBytes uint64
}

var testWork struct {
	recognitions, parses, validationScans, viewScans atomic.Uint64
	tokenBytes, keyOrders, valueOrders, orderBytes   atomic.Uint64
	factWrites, memberships, tuples, groups, atoms   atomic.Uint64
	search                                           [searchSiteCount]struct{ calls, bytes atomic.Uint64 }
}

func ResetTestWork() {
	testWork.recognitions.Store(0)
	testWork.parses.Store(0)
	testWork.validationScans.Store(0)
	testWork.viewScans.Store(0)
	testWork.tokenBytes.Store(0)
	testWork.keyOrders.Store(0)
	testWork.valueOrders.Store(0)
	testWork.orderBytes.Store(0)
	testWork.factWrites.Store(0)
	testWork.memberships.Store(0)
	testWork.tuples.Store(0)
	testWork.groups.Store(0)
	testWork.atoms.Store(0)
	for i := range testWork.search {
		testWork.search[i].calls.Store(0)
		testWork.search[i].bytes.Store(0)
	}
}

func ReadTestWork() TestWork {
	w := TestWork{
		Recognitions: testWork.recognitions.Load(), Parses: testWork.parses.Load(),
		ValidationScans: testWork.validationScans.Load(), ViewScans: testWork.viewScans.Load(),
		TokenBytes: testWork.tokenBytes.Load(), KeyOrders: testWork.keyOrders.Load(),
		ValueOrders: testWork.valueOrders.Load(), OrderBytes: testWork.orderBytes.Load(),
		FactWrites: testWork.factWrites.Load(), Memberships: testWork.memberships.Load(),
		TupleComparisons: testWork.tuples.Load(), GroupVisits: testWork.groups.Load(), PredicateVisits: testWork.atoms.Load(),
	}
	for i := range testWork.search {
		w.Search[i] = TestSearchWork{testWork.search[i].calls.Load(), testWork.search[i].bytes.Load()}
		w.SearchCalls += w.Search[i].Calls
		w.SearchBytes += w.Search[i].LogicalBytes
	}
	return w
}

func hookRecognition() { testWork.recognitions.Add(1) }
func hookParse()       { testWork.parses.Add(1) }
func hookScan(view bool) {
	if view {
		testWork.viewScans.Add(1)
	} else {
		testWork.validationScans.Add(1)
	}
}

func hookIndex(site searchSite, s string, index int, reverse bool) {
	n := len(s)
	if index >= 0 {
		if reverse {
			n -= index
		} else {
			n = index + 1
		}
	}
	testWork.search[site].calls.Add(1)
	testWork.search[site].bytes.Add(uint64(n))
}

func hookTokenByte() { testWork.tokenBytes.Add(1) }
func hookOrder(a, b string, key bool) {
	if key {
		testWork.keyOrders.Add(1)
	} else {
		testWork.valueOrders.Add(1)
	}
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			n = i + 1
			break
		}
	}
	testWork.orderBytes.Add(uint64(n))
}

func hookFactWrite()  { testWork.factWrites.Add(1) }
func hookMembership() { testWork.memberships.Add(1) }
func hookTuple()      { testWork.tuples.Add(1) }
func hookGroup()      { testWork.groups.Add(1) }
func hookPredicate()  { testWork.atoms.Add(1) }
