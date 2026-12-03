package freedom

import (
	"context"
	"io"
	"path/filepath"
	"time"

	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/proxyidentity"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
)

func (h *Handler) ValidateProxyIdentityTarget() error {
	if h.config == nil || h.usesDialerProxy || h.config.ProxyProtocol == 1 ||
		h.config.ProxyProtocol > 2 || h.config.Fragment != nil || len(h.config.Noises) > 0 {
		return errors.New("incompatible proxy identity Freedom settings")
	}
	redirect := h.config.DestinationOverride
	if redirect == nil || redirect.Network != net.Network_UNIX || redirect.Server == nil ||
		redirect.Server.Address == nil {
		return errors.New("proxy identity requires an absolute Unix stream redirect")
	}
	address, ok := redirect.Server.Address.Address.(*net.IPOrDomain_Domain)
	if !ok || address == nil || !filepath.IsAbs(address.Domain) {
		return errors.New("proxy identity requires an absolute Unix stream redirect")
	}
	return nil
}

func (h *Handler) writeProxyIdentity(ctx context.Context, writer io.Writer, action *proxyidentity.Action, inbound *session.Inbound) error {
	if err := ctx.Err(); err != nil {
		action.Reject()
		return err
	}
	instance := core.FromContext(ctx)
	if h.ValidateProxyIdentityTarget() != nil || inbound == nil || inbound.User == nil || instance == nil {
		action.Reject()
		return errors.New("proxy identity missing authenticated stream context")
	}
	record, err := action.SealRecord(&proxyidentity.Claims{
		CoreInstanceId:    instance.ControlInstanceID(),
		InboundInstanceId: inbound.InstanceID,
		InboundTag:        inbound.OriginTag,
		Email:             inbound.User.Email,
		RuleTag:           session.ProxyIdentityRuleTagFromContext(ctx),
		IssuedUnixNs:      time.Now().UnixNano(),
	})
	if err != nil {
		return err
	}
	if err := writeIdentityRecord(writer, record); err != nil {
		action.Reject()
		return err
	}
	if err := ctx.Err(); err != nil {
		action.Reject()
		return err
	}
	action.Written()
	return nil
}

func withIdentityWrite(ctx context.Context, conn net.Conn, write func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline := time.Now().Add(2 * time.Second)
	if limit, ok := ctx.Deadline(); ok && limit.Before(deadline) {
		deadline = limit
	}
	if err := conn.SetWriteDeadline(deadline); err != nil {
		return errors.New("failed to bound proxy identity write")
	}
	closed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		conn.Close()
		close(closed)
	})
	defer func() {
		if !stop() {
			<-closed
		}
	}()
	if err := write(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := conn.SetWriteDeadline(time.Time{}); err != nil {
		return errors.New("failed to restore stream deadline")
	}
	return nil
}

func writeIdentityRecord(writer io.Writer, record []byte) error {
	for len(record) != 0 {
		n, err := writer.Write(record)
		if n < 0 || n > len(record) {
			return io.ErrShortWrite
		}
		record = record[n:]
		if err != nil || n == 0 {
			if err != nil {
				return errors.New("failed to write proxy identity")
			}
			return io.ErrShortWrite
		}
	}
	return nil
}
