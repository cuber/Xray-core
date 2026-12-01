package protocol

import "github.com/xtls/xray-core/common/protocol/userroute"

// DescribeUserRoute reports bound bytes, never a desired account identity.
func DescribeUserRoute(raw string) *UserRouteIdentity {
	var view userroute.View
	state := view.Parse(raw)
	result := &UserRouteIdentity{Status: UserRouteIdentityStatus(int32(state) + 1)}
	if state != userroute.Valid {
		return result
	}
	result.Principal, result.Landing = view.Principal(), view.Landing()
	for i := 0; i < view.FactCount(); i++ {
		key, value := view.Fact(i)
		if len(result.Attributes) == 0 || result.Attributes[len(result.Attributes)-1].Key != key {
			result.Attributes = append(result.Attributes, &UserRouteAttribute{Key: key})
		}
		attr := result.Attributes[len(result.Attributes)-1]
		attr.Values = append(attr.Values, value)
	}
	return result
}
