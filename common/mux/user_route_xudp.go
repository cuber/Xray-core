package mux

import (
	"context"
	"strings"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/common/signal/done"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport/pipe"
)

type xudpResponseReader struct {
	reader buf.Reader
	done   <-chan struct{}
}

func (r *xudpResponseReader) ReadMultiBuffer() (buf.MultiBuffer, error) {
	return r.reader.(*pipe.Reader).ReadMultiBufferDone(r.done)
}

func (x *XUDP) retireLocked() {
	if x.closing && x.closeFinished && x.initializers == 0 && x.handles == 0 && XUDPManager.Map[x.GlobalID] == x {
		delete(XUDPManager.Map, x.GlobalID)
	}
}

func (x *XUDP) finish(initializer bool) {
	x.epoch.BeginMutation()
	XUDPManager.Lock()
	if initializer {
		x.initializers--
	} else {
		x.handles--
	}
	x.retireLocked()
	XUDPManager.Unlock()
	x.epoch.EndMutation()
}

// ClaimXUDPUsers fences retained links before running their close callbacks.
func ClaimXUDPUsers(epoch *session.LifecycleEpoch, match func(string) bool) []func() {
	return claimXUDP(epoch, match, false)
}

// StopXUDP includes unbound retained links during handler shutdown only.
func StopXUDP(epoch *session.LifecycleEpoch) []func() {
	return claimXUDP(epoch, func(string) bool { return true }, true)
}

func claimXUDP(epoch *session.LifecycleEpoch, match func(string) bool, includeUnbound bool) []func() {
	epoch.BeginMutation()
	defer epoch.EndMutation()
	XUDPManager.Lock()
	defer XUDPManager.Unlock()
	var closers []func()
	for _, x := range XUDPManager.Map {
		if x.epoch == epoch && !x.closing && (includeUnbound || x.user != "") && match(x.user) {
			x.closing = true
			closers = append(closers, x.Interrupt)
		}
	}
	return closers
}

func XUDPClosingUsers(epoch *session.LifecycleEpoch) map[string]uint64 {
	XUDPManager.Lock()
	defer XUDPManager.Unlock()
	users := make(map[string]uint64)
	for _, x := range XUDPManager.Map {
		if x.epoch == epoch && x.closing {
			users[x.user]++
		}
	}
	return users
}

func (w *ServerWorker) handleXUDP(ctx context.Context, meta *FrameMetadata, reader *buf.BufferedReader) error {
	mb, err := NewPacketReader(reader, &meta.Target).ReadMultiBuffer()
	if err != nil {
		return err
	}
	defer func() { buf.ReleaseMulti(mb) }()
	var user, tag string
	var epoch *session.LifecycleEpoch
	if inbound := session.InboundFromContext(ctx); inbound != nil {
		if inbound.User != nil {
			user = inbound.User.Email
		}
		tag, epoch = inbound.Tag, inbound.LifecycleEpoch
		if observer := inbound.DispatchLifecycle; observer != nil {
			if !observer.BeginDispatch() {
				return context.Canceled
			}
			defer observer.EndDispatch()
		}
	}
	key := strings.ToLower(user)
	epoch.BeginMutation()
	XUDPManager.Lock()
	x := XUDPManager.Map[meta.GlobalID]
	if x != nil && (x.ownerKey != key || x.user != user || x.inbound != tag || x.epoch != epoch) {
		XUDPManager.Unlock()
		epoch.EndMutation()
		return errors.New("XUDP owner conflict").Base(routing.ErrRouteDropped)
	}
	if x != nil && (x.closing || x.Status == Initializing) {
		XUDPManager.Unlock()
		epoch.EndMutation()
		return nil
	}
	if x == nil {
		x = &XUDP{GlobalID: meta.GlobalID, user: user, ownerKey: key, inbound: tag, epoch: epoch}
		XUDPManager.Map[meta.GlobalID] = x
	}
	x.Status = Initializing
	x.initializers++
	previous := x.Mux
	XUDPManager.Unlock()
	epoch.EndMutation()
	defer x.finish(true)
	success := false
	defer func() {
		if !success {
			x.Interrupt()
		}
	}()
	if previous != nil {
		_ = previous.Close(false)
		select {
		case <-previous.readDone:
		case <-ctx.Done():
			return ctx.Err()
		}
		backup := buf.New()
		_, _ = backup.Write(mb[0].Bytes())
		backup.UDP = mb[0].UDP
		payload := mb
		mb = nil
		if err := previous.output.WriteMultiBuffer(payload); err != nil {
			// The retained route expired naturally; reuse the first packet on a new route.
			common.Interrupt(previous.input)
			common.Close(previous.output)
			mb = buf.MultiBuffer{backup}
		} else {
			backup.Release()
		}
	}
	if mb != nil {
		ctx = session.ContextWithTimeoutOnly(ctx, true)
		link, err := w.dispatcher.Dispatch(ctx, meta.Target)
		if err != nil {
			return errors.New("failed to dispatch XUDP").Base(err)
		}
		epoch.BeginMutation()
		XUDPManager.Lock()
		claimed := x.closing
		if !claimed {
			x.Mux = &Session{input: link.Reader, output: link.Writer}
		}
		XUDPManager.Unlock()
		epoch.EndMutation()
		if claimed {
			common.Interrupt(link.Reader)
			common.Close(link.Writer)
			return context.Canceled
		}
		payload := mb
		mb = nil
		if err := link.Writer.WriteMultiBuffer(payload); err != nil {
			return err
		}
	}
	epoch.BeginMutation()
	XUDPManager.Lock()
	if x.closing || ctx.Err() != nil {
		XUDPManager.Unlock()
		epoch.EndMutation()
		return context.Canceled
	}
	current := &Session{
		input: x.Mux.input, output: x.Mux.output, parent: w.sessionManager, ID: meta.SessionID,
		transferType: protocol.TransferTypePacket, XUDP: x, done: done.New(), readDone: make(chan struct{}),
	}
	x.Mux, x.Status = current, Active
	x.handles++
	XUDPManager.Unlock()
	epoch.EndMutation()
	if !w.sessionManager.Add(current) {
		_ = current.Close(false)
		close(current.readDone)
		x.finish(false)
		return errors.New("failed to add XUDP session")
	}
	success = true
	go func() {
		defer x.finish(false)
		handle(ctx, current, w.link.Writer)
	}()
	return nil
}
