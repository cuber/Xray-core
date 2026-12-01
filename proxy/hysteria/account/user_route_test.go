package account

import (
	"testing"

	"github.com/xtls/xray-core/common/protocol"
)

func TestUserRouteHy2RelayGrantAndVRCopy(t *testing.T) {
	if _, err := (&Account{Auth: "owner", Relay: []string{"Alice@landing;mode=us"}}).AsAccount(); err == nil {
		t.Fatal("mutable relay grant admitted")
	}
	a, err := (&Account{Auth: "11111111-2222-1333-8444-555555555555", Relay: []string{"legacy@landing"}}).AsAccount()
	if err != nil {
		t.Fatal(err)
	}
	u := &protocol.MemoryUser{Email: "Alice@landing;mode=us", Account: a}
	v := NewValidator()
	if err := v.Add(u); err != nil {
		t.Fatal(err)
	}
	copy := v.Get("11111111-2222-2333-8444-555555555555")
	if copy == nil || copy == u || copy.Email != u.Email || v.GetByEmail(copy.Email) != u {
		t.Fatal("VR identity cannot be revalidated by exact email")
	}
}
