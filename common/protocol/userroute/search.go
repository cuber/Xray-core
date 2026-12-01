//go:build !xray_testhooks

package userroute

import "strings"

// Keep the default wrappers below the compiler's inlining budget. The tagged
// test build measures the same operations without adding production hook calls.
func indexByte(s string, c byte, _ searchSite) int     { return strings.IndexByte(s, c) }
func lastIndexByte(s string, c byte, _ searchSite) int { return strings.LastIndexByte(s, c) }
func compareTokens(a, b string, _ bool) int            { return strings.Compare(a, b) }
