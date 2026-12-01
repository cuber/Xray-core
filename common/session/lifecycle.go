package session

import (
	"crypto/rand"
	"encoding/hex"
	"sync/atomic"

	"github.com/xtls/xray-core/common"
)

// LifecycleEpoch lets control-plane readers detect concurrent ownership changes
// across one handler's existing registries, without a new data-plane mutex.
type LifecycleEpoch struct {
	writers atomic.Int64
	version atomic.Uint64
}

func (e *LifecycleEpoch) BeginMutation() {
	if e != nil {
		e.writers.Add(1)
	}
}

func (e *LifecycleEpoch) EndMutation() {
	if e != nil {
		e.version.Add(1)
		e.writers.Add(-1)
	}
}

func (e *LifecycleEpoch) SnapshotVersion() (uint64, bool) {
	if e == nil || e.writers.Load() != 0 {
		return 0, false
	}
	return e.version.Load(), true
}

func (e *LifecycleEpoch) Unchanged(version uint64) bool {
	return e != nil && e.writers.Load() == 0 && e.version.Load() == version
}

func NewLifecycleID() string {
	var bytes [16]byte
	common.Must2(rand.Read(bytes[:]))
	return hex.EncodeToString(bytes[:])
}
