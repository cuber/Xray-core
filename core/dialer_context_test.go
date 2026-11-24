package core

import (
	"context"
	stdnet "net"
	"sync"
	"testing"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/dns"
	"github.com/xtls/xray-core/transport/internet"
)

type ownedDNS struct{ ip net.IP }

func (*ownedDNS) Type() interface{} { return dns.ClientType() }
func (*ownedDNS) Start() error      { return nil }
func (*ownedDNS) Close() error      { return nil }
func (d *ownedDNS) LookupIP(string, dns.IPOption) ([]net.IP, uint32, error) {
	return []net.IP{d.ip}, 60, nil
}

type taggedOwnedDNS struct {
	ip      net.IP
	mu      sync.Mutex
	tags    []string
	options []dns.IPOption
}

func (*taggedOwnedDNS) Type() interface{} { return dns.ClientType() }
func (*taggedOwnedDNS) Start() error      { return nil }
func (*taggedOwnedDNS) Close() error      { return nil }
func (d *taggedOwnedDNS) LookupIP(_ string, option dns.IPOption) ([]net.IP, uint32, error) {
	d.mu.Lock()
	d.tags = append(d.tags, option.OutboundTag)
	d.options = append(d.options, option)
	d.mu.Unlock()
	if (d.ip.To4() != nil && !option.IPv4Enable) || (d.ip.To4() == nil && !option.IPv6Enable) {
		return nil, 0, nil
	}
	return []net.IP{d.ip}, 60, nil
}

func TestOutboundDNSContextPreservesFamiliesAndFallbackTag(t *testing.T) {
	for _, item := range []struct {
		name     string
		strategy internet.DomainStrategy
		source   net.Address
		answer   string
		calls    int
		wantErr  bool
	}{
		{"fallback6", internet.DomainStrategy_FORCE_IP46, nil, "2001:db8::1", 2, false},
		{"source6", internet.DomainStrategy_FORCE_IP46, net.ParseAddress("2001:db8::2"), "2001:db8::1", 1, false},
		{"source4", internet.DomainStrategy_FORCE_IP64, net.ParseAddress("192.0.2.2"), "192.0.2.1", 1, false},
		{"familyMismatch", internet.DomainStrategy_FORCE_IP6, net.ParseAddress("192.0.2.2"), "2001:db8::1", 1, true},
	} {
		t.Run(item.name, func(t *testing.T) {
			instance := new(Instance)
			resolver := &taggedOwnedDNS{ip: net.ParseIP(item.answer)}
			instance.AddFeature(resolver)
			ips, err := internet.LookupForOutboundIPContext(toContext(context.Background(), instance), "family.invalid", item.strategy, item.source, "own-view")
			if (err != nil) != item.wantErr || (!item.wantErr && (len(ips) != 1 || !ips[0].Equal(resolver.ip))) {
				t.Fatalf("family result=%v err=%v", ips, err)
			}
			if len(resolver.options) != item.calls {
				t.Fatalf("%d lookups, want%d", len(resolver.options), item.calls)
			}
			for _, option := range resolver.options {
				if option.OutboundTag != "own-view" {
					t.Fatal("fallback discarded the outbound tag")
				}
				if item.source != nil && ((item.source.Family().IsIPv4() && option.IPv6Enable) || (item.source.Family().IsIPv6() && option.IPv4Enable)) {
					t.Fatal("lookup ignored the source address family")
				}
			}
		})
	}
}

func TestOutboundDNSContextOwnerAndTag(t *testing.T) {
	first, second := new(Instance), new(Instance)
	a := &taggedOwnedDNS{ip: net.ParseIP("192.0.2.1")}
	b := &taggedOwnedDNS{ip: net.ParseIP("192.0.2.2")}
	first.AddFeature(a)
	second.AddFeature(b)
	internet.InitSystemDialer(b, nil)
	defer internet.InitSystemDialer(nil, nil)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, tc := range []struct {
				instance *Instance
				resolver *taggedOwnedDNS
				tag      string
			}{{first, a, "first"}, {second, b, "second"}} {
				ips, err := internet.LookupForOutboundIPContext(toContext(context.Background(), tc.instance), "same.invalid", internet.DomainStrategy_FORCE_IP4, nil, tc.tag)
				if err != nil || len(ips) != 1 || !ips[0].Equal(tc.resolver.ip) {
					t.Errorf("owner %s = %v, %v", tc.tag, ips, err)
				}
			}
		}()
	}
	wg.Wait()
	for _, item := range []struct {
		resolver *taggedOwnedDNS
		tag      string
	}{{a, "first"}, {b, "second"}} {
		if len(item.resolver.tags) != 32 {
			t.Fatalf("%s got %d queries, want32", item.tag, len(item.resolver.tags))
		}
		for _, tag := range item.resolver.tags {
			if tag != item.tag {
				t.Fatalf("%s received another outbound's tag %q", item.tag, tag)
			}
		}
	}
	if _, err := internet.LookupForOutboundIPContext(context.Background(), "same.invalid", internet.DomainStrategy_FORCE_IP4, nil, "first"); err == nil {
		t.Fatal("ownerless tagged lookup borrowed the global client")
	}
}

func TestDialSystemTagsOnlyFreedomBusinessTargets(t *testing.T) {
	listener, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	instance := new(Instance)
	resolver := &taggedOwnedDNS{ip: net.LocalHostIP.IP()}
	instance.AddFeature(resolver)
	for _, name := range []string{"freedom", "socks", "vless", "anytls"} {
		ctx := session.ContextWithOutbounds(toContext(context.Background(), instance), []*session.Outbound{{Name: name, Tag: "bound", Target: net.TCPDestination(net.DomainAddress("fixture.invalid"), 80)}})
		conn, err := internet.DialSystem(ctx, net.TCPDestination(net.DomainAddress("fixture.invalid"), net.Port(listener.Addr().(*stdnet.TCPAddr).Port)), &internet.SocketConfig{DomainStrategy: internet.DomainStrategy_FORCE_IP4})
		if err != nil {
			t.Fatal(err)
		}
		conn.Close()
		want := ""
		if name == "freedom" {
			want = "bound"
		}
		if got := resolver.tags[len(resolver.tags)-1]; got != want {
			t.Fatalf("%s lookup tag=%q, want%q", name, got, want)
		}
	}
}

func TestDialerDNSRequestOwner(t *testing.T) {
	first, second := new(Instance), new(Instance)
	a, b := &ownedDNS{net.ParseIP("192.0.2.1")}, &ownedDNS{net.ParseIP("192.0.2.2")}
	first.AddFeature(a)
	second.AddFeature(b)
	internet.InitSystemDialer(b, nil)
	defer internet.InitSystemDialer(nil, nil)
	for _, tc := range []struct {
		s    *Instance
		want net.IP
	}{{first, a.ip}, {second, b.ip}, {first, a.ip}} {
		ips, err := internet.LookupForIPContext(toContext(context.Background(), tc.s), "same.invalid", internet.DomainStrategy_USE_IP, nil)
		if err != nil || len(ips) != 1 || !ips[0].Equal(tc.want) {
			t.Fatalf("owner DNS: %v, %v; want %v", ips, err, tc.want)
		}
	}
	if _, err := internet.LookupForIPContext(context.Background(), "same.invalid", internet.DomainStrategy_USE_IP, nil); err == nil {
		t.Fatal("ownerless lookup borrowed global DNS")
	}
	ips, err := internet.LookupForIP("same.invalid", internet.DomainStrategy_USE_IP, nil)
	if err != nil || len(ips) != 1 || !ips[0].Equal(b.ip) {
		t.Fatalf("legacy lookup compatibility: %v %v", ips, err)
	}
}
