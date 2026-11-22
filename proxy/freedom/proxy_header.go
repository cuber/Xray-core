package freedom

import (
	"github.com/pires/go-proxyproto"

	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
)

// A Unix backend has no IP tuple. Preserve the accepted TCP tuple instead of
// asking go-proxyproto to combine TCP and Unix addresses (which yields LOCAL).
func forwardingHeader(version byte, inbound *session.Inbound, backend net.Addr) (*proxyproto.Header, error) {
	if inbound == nil || inbound.Source.Address == nil {
		return nil, errors.New("PROXY forwarding requires inbound source metadata")
	}
	source := inbound.Source.RawNetAddr()
	if _, unix := backend.(*net.UnixAddr); unix && inbound.Source.Network == net.Network_TCP {
		local := inbound.Local
		if !inbound.Source.Address.Family().IsIP() || inbound.Source.Port == 0 ||
			local.Network != net.Network_TCP || local.Address == nil || !local.Address.Family().IsIP() || local.Port == 0 {
			return nil, errors.New("TCP to Unix PROXY forwarding requires an accepted IP tuple")
		}
		backend = local.RawNetAddr()
		header := proxyproto.HeaderProxyFromAddrs(version, source, backend)
		if header.Command != proxyproto.PROXY || header.TransportProtocol == proxyproto.UNSPEC {
			return nil, errors.New("TCP to Unix PROXY forwarding has incompatible IP families")
		}
		return header, nil
	}
	return proxyproto.HeaderProxyFromAddrs(version, source, backend), nil
}
