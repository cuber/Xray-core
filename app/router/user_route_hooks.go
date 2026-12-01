//go:build !xray_testhooks

package router

const userRouteHooksEnabled = false

func hookUserRoutePass()              {}
func hookUserRouteRule()              {}
func hookUserRouteBucket(string, int) {}
func hookUserRouteLegacyGroup()       {}
func hookUserRouteCompileSort()       {}
func hookUserRouteCompileComparison() {}
func hookUserRouteCompileAdjacent()   {}
