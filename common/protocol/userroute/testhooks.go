//go:build !xray_testhooks

package userroute

const testHooksEnabled = false

func hookRecognition() {}
func hookParse()       {}
func hookScan(bool)    {}
func hookTokenByte()   {}
func hookFactWrite()   {}
func hookMembership()  {}
func hookTuple()       {}
func hookGroup()       {}
func hookPredicate()   {}
