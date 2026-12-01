package internet

import "testing"

type userRouteQuicConn struct{ fakeQuicConn }

func (c userRouteQuicConn) CloseByControl(string) error { c.done.Store(true); return nil }

func TestUserRouteQuicClosingRetirementOrders(t *testing.T) {
	for _, retireFirst := range []bool{false, true} {
		s := new(QuicStatsSet)
		c := userRouteQuicConn{newFakeQuicConn(1)}
		s.Add(c)
		s.SetUser(c, "Alice@landing;mode=us")
		c.packets.Store(40)
		if len(s.Claim(func(string) bool { return true })) != 1 {
			t.Fatal("claim")
		}
		if retireFirst {
			s.Remove(c)
		} else {
			s.CloseFinished(c)
		}
		if s.ClosingUsers()["Alice@landing;mode=us"] != 1 {
			t.Fatal("first completion erased obligation")
		}
		if retireFirst {
			s.CloseFinished(c)
		} else {
			s.Remove(c)
		}
		if len(s.ClosingUsers()) != 0 || s.Report(false).Totals.PacketsSent != 40 {
			t.Fatal("retirement leak or folded counters counted twice")
		}
	}
}
