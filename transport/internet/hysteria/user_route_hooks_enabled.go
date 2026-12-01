//go:build xray_testhooks

package hysteria

import (
	"sync/atomic"

	"github.com/xtls/xray-core/common/protocol"
)

type userRouteAuthStage uint8

const (
	userRouteAuthLookup userRouteAuthStage = iota
	userRouteAuthPublished
	userRouteAuthValidated
)

type userRouteAuthObserver struct {
	observe func(userRouteAuthStage, *httpHandler, *protocol.MemoryUser)
}

// Only tagged tests install an observer. Publication of the test observer itself is race-safe.
var userRouteAuthTestObserver atomic.Pointer[userRouteAuthObserver]

func userRouteAuthObserve(stage userRouteAuthStage, h *httpHandler, user *protocol.MemoryUser) {
	if hook := userRouteAuthTestObserver.Load(); hook != nil {
		hook.observe(stage, h, user)
	}
}

func userRouteAuthAfterLookup(h *httpHandler, user *protocol.MemoryUser) {
	userRouteAuthObserve(userRouteAuthLookup, h, user)
}

func userRouteAuthAfterPublish(h *httpHandler, user *protocol.MemoryUser) {
	userRouteAuthObserve(userRouteAuthPublished, h, user)
}

func userRouteAuthAfterValidation(h *httpHandler, user *protocol.MemoryUser) {
	userRouteAuthObserve(userRouteAuthValidated, h, user)
}
