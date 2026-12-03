package outbound

import (
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/transport/internet/headers/noop"
	"github.com/xtls/xray-core/transport/internet/tcp"
)

// ValidateProxyIdentityTarget is checked at admission and again on the handler
// actually selected, so replacement cannot prefix an incompatible handshake.
func (h *Handler) ValidateProxyIdentityTarget() error {
	if h.DialerProxy() != "" || (h.mux != nil && h.mux.Enabled) ||
		(h.xudp != nil && h.xudp.Enabled) {
		return errors.New("proxy identity does not support chained or multiplexed outbounds")
	}
	if stream := h.streamSettings; stream != nil {
		tcpSettings, ok := stream.ProtocolSettings.(*tcp.Config)
		if stream.ProtocolName != "tcp" || !ok || tcpSettings == nil ||
			stream.SecurityType != "" || stream.SecuritySettings != nil || stream.FinalMask != nil ||
			stream.DownloadSettings != nil || stream.Destination != nil {
			return errors.New("proxy identity requires an unwrapped local stream transport")
		}
		if header := tcpSettings.HeaderSettings; header != nil {
			settings, err := header.GetInstance()
			plain, ok := settings.(*noop.ConnectionConfig)
			if err != nil || !ok || plain == nil || len(plain.ProtoReflect().GetUnknown()) != 0 {
				return errors.New("proxy identity does not support a transport header")
			}
		}
	}
	validator, ok := h.proxy.(interface{ ValidateProxyIdentityTarget() error })
	if !ok {
		return errors.New("proxy identity requires a local Unix Freedom target")
	}
	return validator.ValidateProxyIdentityTarget()
}
