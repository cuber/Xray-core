//go:build !xray_testhooks

package hysteria

import "github.com/xtls/xray-core/common/protocol"

// Production builds erase these test boundaries without a callback, lock or allocation.
func userRouteAuthAfterLookup(*httpHandler, *protocol.MemoryUser)     {}
func userRouteAuthAfterPublish(*httpHandler, *protocol.MemoryUser)    {}
func userRouteAuthAfterValidation(*httpHandler, *protocol.MemoryUser) {}
