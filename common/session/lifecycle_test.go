package session

import "testing"

func TestUserRouteLifecycleEpoch(t *testing.T) {
	e := new(LifecycleEpoch)
	v, ok := e.SnapshotVersion()
	if !ok || !e.Unchanged(v) {
		t.Fatal("idle epoch unavailable")
	}
	e.BeginMutation()
	if _, ok := e.SnapshotVersion(); ok || e.Unchanged(v) {
		t.Fatal("writer hidden")
	}
	e.BeginMutation()
	e.EndMutation()
	if e.Unchanged(v) {
		t.Fatal("overlapping writer hidden")
	}
	e.EndMutation()
	if e.Unchanged(v) {
		t.Fatal("transition not detected")
	}
	if _, ok := e.SnapshotVersion(); !ok {
		t.Fatal("epoch did not return to idle")
	}
	if NewLifecycleID() == NewLifecycleID() {
		t.Fatal("instance IDs reused")
	}
}
