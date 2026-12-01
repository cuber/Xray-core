//go:build xray_testhooks

package router

import (
	"fmt"
	"math/bits"
	"strings"
	"testing"

	"github.com/xtls/xray-core/common/protocol/userroute"
)

func TestUserRouteQualificationRecognitionReuse(t *testing.T) {
	for _, principalBytes := range []int{0, 64, 65536} {
		for _, facts := range []int{1, 8, 32, 128} {
			for _, count := range []int{1, 8, 64, 512} {
				for _, kind := range []string{"typed", "typed-miss", "typed-dns", "typed-dns-miss"} {
					r, ctx, resolver := qualificationRouteFixture(t, count, kind)
					ctx.Inbound.User.Email = qualificationRaw(principalBytes, facts)
					resetUserRouteTestWork()
					userroute.ResetTestWork()
					_, _ = r.PickRoute(ctx)
					shared, sharedRoute := userroute.ReadTestWork(), readUserRouteTestWork()
					passes := uint64(1)
					if strings.Contains(kind, "dns") {
						passes = 2
						if resolver.calls != 1 {
							t.Fatalf("DNS wrapper did not resolve in pass two: %d", resolver.calls)
						}
					}
					if shared.Parses != 1 || shared.Recognitions != 2 || shared.ViewScans != 1 || shared.ValidationScans != 0 || sharedRoute.Passes != passes || sharedRoute.Rules != passes*uint64(count) {
						t.Fatalf("shared frame was reparsed/copied across rules/passes: parser=%+v route=%+v", shared, sharedRoute)
					}
					resetUserRouteTestWork()
					userroute.ResetTestWork()
					_, _ = qualificationIndependentRoute(r, ctx)
					independent, independentRoute := userroute.ReadTestWork(), readUserRouteTestWork()
					visits := passes * uint64(count)
					if independent.Parses != visits || independent.ViewScans != visits || independent.ValidationScans != 1 || independent.Recognitions != 1+2*visits || independentRoute.Rules != visits {
						t.Fatalf("independent baseline did not execute real production parsers: %+v route=%+v", independent, independentRoute)
					}
					if count > 1 && independent.SearchBytes <= shared.SearchBytes {
						t.Fatal("independent baseline hid repeated logical scans")
					}
					// Adding the pre-dispatch admission backstop is an explicit,
					// separately measured scan, not silently included in Router counts.
					userroute.ResetTestWork()
					if err := userroute.Validate(ctx.GetUser()); err != nil {
						t.Fatal(err)
					}
					defense := userroute.ReadTestWork()
					if defense.Recognitions != 1 || defense.ValidationScans != 1 || defense.Parses != 0 {
						t.Fatalf("defensive check accounting=%+v", defense)
					}
					at := strings.LastIndexByte(ctx.GetUser(), '@')
					t.Logf("K=%d S=%d F=%d R=%d kind=%s shared(recognition=%d parse=%d logicalBytes=%d) independent(recognition=%d parse=%d logicalBytes=%d) admission(recognition=%d validation=%d logicalBytes=%d)", at, len(ctx.GetUser())-at-1, facts, count, kind, shared.Recognitions, shared.Parses, shared.SearchBytes, independent.Recognitions, independent.Parses, independent.SearchBytes, defense.Recognitions, defense.ValidationScans, defense.SearchBytes)
				}
			}
		}
	}
}

func TestUserRouteQualificationBucketVisits(t *testing.T) {
	for _, count := range []int{1, 2, 8, 32, 64, 128} {
		for _, shared := range []bool{false, true} {
			m := qualificationIndexMatcher(t, count, shared)
			index := qualificationSorted(m)
			landing := fmt.Sprintf("l%03d", count-1)
			if shared {
				landing = "target"
			}
			raw := "qualification@example.test@" + landing + ";mode=missing"
			var view userroute.View
			if view.Parse(raw) != userroute.Valid {
				t.Fatal("invalid test identity")
			}
			resetUserRouteTestWork()
			userroute.ResetTestWork()
			if m.applyView(raw, &view) {
				t.Fatal("negative map lookup matched")
			}
			mapWork, groupWork := readUserRouteTestWork(), userroute.ReadTestWork()
			wantGroups := uint64(1)
			if shared {
				wantGroups = uint64(count)
			}
			if mapWork.BucketLookups != 2 || mapWork.AttributeBuckets != 1 || mapWork.LandingBuckets != 1 || groupWork.GroupVisits != wantGroups || groupWork.PredicateVisits != wantGroups {
				t.Fatalf("unrelated map buckets/groups visited G=%d shared=%v: %+v %+v", count, shared, mapWork, groupWork)
			}
			userroute.ResetTestWork()
			var sortedWork qualificationIndexWork
			if index.match(raw, &view, &sortedWork) || sortedWork.groups != wantGroups || userroute.ReadTestWork().GroupVisits != wantGroups || sortedWork.comparisons > uint64(2*bits.Len(uint(len(index.keys)))) {
				t.Fatalf("sorted work/oracle mismatch: %+v", sortedWork)
			}
			t.Logf("G=%d shared=%v mapLookups=%d actualMapGroups=%d sortedLookups=%d sortedComparisons=%d logicalComparisonBytes=%d actualSortedGroups=%d (map internal hash work is opaque)", count, shared, mapWork.BucketLookups, groupWork.GroupVisits, sortedWork.lookups, sortedWork.comparisons, sortedWork.comparisonBytes, sortedWork.groups)
		}
	}
	m, err := CompileUserMatcher([]string{"attr:flag=yes", "landing:target;attr:mode=us", "landing:unrelated;attr:mode=us"})
	if err != nil {
		t.Fatal(err)
	}
	var view userroute.View
	raw := "qualification@example.test@target;mode=us"
	view.Parse(raw)
	resetUserRouteTestWork()
	userroute.ResetTestWork()
	if !m.applyView(raw, &view) || readUserRouteTestWork().BucketLookups != 2 || userroute.ReadTestWork().GroupVisits != 2 {
		t.Fatal("attribute-only plus actual landing must visit exactly two groups")
	}
}

func TestUserRouteQualificationCompileWork(t *testing.T) {
	for _, count := range []int{1, 8, 32, 64, 128} {
		expressions := make([]string, count)
		for i := range expressions {
			expressions[i] = fmt.Sprintf("landing:l%03d;attr:mode=us", count-i-1)
		}
		resetUserRouteTestWork()
		m, err := CompileUserMatcher(expressions)
		if err != nil {
			t.Fatal(err)
		}
		work := readUserRouteTestWork()
		if len(m.groups) != count || work.CompileSorts != 1 || work.CompileAdjacent != uint64(count-1) || work.CompileComparisons > uint64(4*count*bits.Len(uint(count))) {
			t.Fatalf("compiler comparison bound G=%d: %+v", count, work)
		}
		t.Logf("rawGroups=%d measuredSortComparisons=%d adjacentDedupComparisons=%d", count, work.CompileComparisons, work.CompileAdjacent)
	}
}
