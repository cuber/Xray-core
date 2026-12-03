package inbound

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	c "github.com/xtls/xray-core/common/ctx"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/mux"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/common/signal/done"
	"github.com/xtls/xray-core/common/task"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/features/stats"
	"github.com/xtls/xray-core/proxy"
	hysteria_proxy "github.com/xtls/xray-core/proxy/hysteria"
	"github.com/xtls/xray-core/transport"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/hysteria"
	"github.com/xtls/xray-core/transport/internet/stat"
	"github.com/xtls/xray-core/transport/internet/tcp"
	"github.com/xtls/xray-core/transport/internet/udp"
	"github.com/xtls/xray-core/transport/pipe"
)

type worker interface {
	Start() error
	Close() error
	Port() net.Port
	Proxy() proxy.Inbound
}

type acceptedConnection struct {
	conn          stat.Connection
	cancel        context.CancelFunc
	owner         *streamOwnership
	dispatchState atomic.Uint64
	retiring      bool
	retired       bool
	closeFinished bool
	finished      bool

	// Core spec026 R1: what the connection carries, its user's email once bound, and whether a
	// CloseConnections call has claimed it.
	kind    connKind
	email   atomic.Pointer[string]
	carrier atomic.Uint32 // a mux.Carrier
	closing atomic.Bool
}

type connKind uint8

// The high bit permanently closes child admission; the remaining bits retain
// outstanding children even after the protocol callback has returned.
const dispatchClosed uint64 = 1 << 63

const (
	connTCP connKind = iota
	connHy2Stream
	connHy2UDP
)

func kindOf(conn stat.Connection) connKind {
	if _, ok := conn.(*hysteria.InterConn); ok {
		return connHy2UDP
	}
	if hysteria.IsStream(conn) {
		return connHy2Stream
	}
	return connTCP
}

// bind records the entry's user once; later emails are ignored.
func (e *acceptedConnection) bind(email string) {
	if e.owner != nil {
		e.owner.epoch.BeginMutation()
		defer e.owner.epoch.EndMutation()
	}
	if email != "" {
		e.email.CompareAndSwap(nil, &email)
	}
}

func (e *acceptedConnection) user() string {
	if p := e.email.Load(); p != nil {
		return *p
	}
	return ""
}

// boundDispatcher is a connection's dispatcher: it binds the entry's user, read from the dispatching
// context on the goroutine that wrote it, and marks a carrier before it forwards (Core spec026 R1).
type boundDispatcher struct {
	routing.Dispatcher
	entry     *acceptedConnection
	manager   proxy.UserManager
	validated atomic.Bool
}

// carrierDispatcher is an inbound's mux.Server.
type carrierDispatcher interface {
	Carrier(net.Destination) mux.Carrier
}

func (d *boundDispatcher) observe(ctx context.Context, dest net.Destination) error {
	if d.entry.closing.Load() {
		return context.Canceled
	}
	if d.validated.Load() {
		// Normal children enter DefaultDispatcher's cancellation/admission fence.
		// Mux carriers inherit this context and join their children there as well.
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	inbound := session.InboundFromContext(ctx)
	if inbound == nil || inbound.User == nil || inbound.User.Email == "" {
		return nil
	}
	if c, ok := d.Dispatcher.(carrierDispatcher); ok {
		if carrier := c.Carrier(dest); carrier != mux.NoCarrier {
			d.entry.carrier.CompareAndSwap(uint32(mux.NoCarrier), uint32(carrier))
		}
	}
	if d.entry.email.Load() == nil {
		d.entry.bind(inbound.User.Email)
	}
	if !d.validated.Load() && d.manager != nil {
		current := d.manager.GetUser(ctx, d.entry.user())
		if current == nil || current.Email != d.entry.user() {
			d.entry.cancel()
			abortOrClose(d.entry.conn)()
			return errors.New("authenticated identity was revoked").Base(routing.ErrRouteDropped)
		}
		d.validated.Store(true)
	}
	if d.entry.closing.Load() {
		return context.Canceled
	}
	return ctx.Err()
}

func (d *boundDispatcher) Dispatch(ctx context.Context, dest net.Destination) (*transport.Link, error) {
	if err := d.observe(ctx, dest); err != nil {
		return nil, err
	}
	return d.Dispatcher.Dispatch(ctx, dest)
}

func (d *boundDispatcher) DispatchLink(ctx context.Context, dest net.Destination, link *transport.Link) error {
	if err := d.observe(ctx, dest); err != nil {
		if link != nil {
			common.Interrupt(link.Reader)
			common.Interrupt(link.Writer)
		}
		return err
	}
	return d.Dispatcher.DispatchLink(ctx, dest, link)
}

// streamOwnership serializes publication, not socket I/O or callback execution.
// Entries use pointer identity: a Connection implementation need not be comparable.
type streamOwnership struct {
	epoch     *session.LifecycleEpoch
	mu        sync.Mutex
	closed    bool
	started   bool
	startDone chan struct{}
	closeDone chan struct{}
	hub       internet.Listener
	active    map[*acceptedConnection]struct{}
	starting  sync.WaitGroup
	running   sync.WaitGroup
}

func (s *streamOwnership) beginStart() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.started {
		return false
	}
	s.started = true
	s.startDone = make(chan struct{})
	s.starting.Add(1)
	return true
}

func (s *streamOwnership) finishStart() {
	close(s.startDone)
	s.starting.Done()
}

func (s *streamOwnership) listenerAddr(ctx context.Context) net.Addr {
	s.mu.Lock()
	ready := s.startDone
	s.mu.Unlock()
	if ready != nil {
		select {
		case <-ready:
		case <-ctx.Done():
			return nil
		}
	}
	s.mu.Lock()
	hub := s.hub
	s.mu.Unlock()
	if hub == nil {
		return nil
	}
	return hub.Addr()
}

func (s *streamOwnership) publish(hub internet.Listener) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.hub = hub
	return true
}

func (s *streamOwnership) accept(parent context.Context, conn stat.Connection) (context.Context, *acceptedConnection) {
	s.epoch.BeginMutation()
	ctx, cancel := context.WithCancel(parent)
	entry := &acceptedConnection{conn: conn, cancel: cancel, kind: kindOf(conn), owner: s}
	// A Hy2 stream or UDP session carries its user from the connection's authentication.
	if u, ok := conn.(interface{ User() *protocol.MemoryUser }); ok {
		if user := u.User(); user != nil {
			entry.bind(user.Email)
		}
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		s.epoch.EndMutation()
		cancel()
		conn.Close()
		return nil, nil
	}
	if s.active == nil {
		s.active = make(map[*acceptedConnection]struct{})
	}
	s.active[entry] = struct{}{}
	s.running.Add(1)
	s.mu.Unlock()
	s.epoch.EndMutation()
	return ctx, entry
}

func (s *streamOwnership) retire(entry *acceptedConnection) {
	s.epoch.BeginMutation()
	s.mu.Lock()
	entry.dispatchState.Or(dispatchClosed)
	entry.retiring = true
	s.mu.Unlock()
	s.epoch.EndMutation()
	entry.cancel()
	entry.conn.Close()
	s.epoch.BeginMutation()
	defer s.epoch.EndMutation()
	s.mu.Lock()
	entry.retired = true
	s.finishLocked(entry)
	s.mu.Unlock()
}

func (s *streamOwnership) finishLocked(entry *acceptedConnection) {
	if entry.finished || !entry.retired || entry.dispatchState.Load()&^dispatchClosed != 0 || entry.closing.Load() && !entry.closeFinished {
		return
	}
	entry.finished = true
	delete(s.active, entry)
	s.running.Done()
}

func (s *streamOwnership) closedEntry(entry *acceptedConnection) {
	s.epoch.BeginMutation()
	defer s.epoch.EndMutation()
	s.mu.Lock()
	entry.closeFinished = true
	s.finishLocked(entry)
	s.mu.Unlock()
}

func (e *acceptedConnection) BeginDispatch() bool {
	if e.owner == nil {
		return !e.closing.Load()
	}
	for state := e.dispatchState.Load(); ; state = e.dispatchState.Load() {
		if state&dispatchClosed != 0 || state == dispatchClosed-1 {
			return false
		}
		if e.dispatchState.CompareAndSwap(state, state+1) {
			return true
		}
	}
}

func (e *acceptedConnection) EndDispatch() {
	if e.owner == nil {
		return
	}
	// Only a closed gate's last child can change the observable registry. Live
	// child counts are not control-plane fields and need no global epoch mutation.
	if e.dispatchState.Add(^uint64(0)) != dispatchClosed {
		return
	}
	e.owner.epoch.BeginMutation()
	defer e.owner.epoch.EndMutation()
	e.owner.mu.Lock()
	e.owner.finishLocked(e)
	e.owner.mu.Unlock()
}

// entries copies the live entries; their fields are read after the lock.
func (s *streamOwnership) entries() []*acceptedConnection {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := make([]*acceptedConnection, 0, len(s.active))
	for entry := range s.active {
		entries = append(entries, entry)
	}
	return entries
}

// claim marks the bound entries whose user matches as closing and returns them; an entry already
// claimed by another call is left to it.
func (s *streamOwnership) claim(match func(email string) bool) []*acceptedConnection {
	s.epoch.BeginMutation()
	defer s.epoch.EndMutation()
	s.mu.Lock()
	defer s.mu.Unlock()
	var claimed []*acceptedConnection
	for entry := range s.active {
		email := entry.user()
		if email == "" || !match(email) {
			continue
		}
		if entry.closing.CompareAndSwap(false, true) {
			entry.dispatchState.Or(dispatchClosed)
			claimed = append(claimed, entry)
		}
	}
	return claimed
}

func (s *streamOwnership) stop() error {
	s.mu.Lock()
	if s.closed {
		done := s.closeDone
		s.mu.Unlock()
		<-done
		return nil
	}
	s.closeDone = make(chan struct{})
	connections := make([]*acceptedConnection, 0, len(s.active))
	for entry := range s.active {
		entry.dispatchState.Or(dispatchClosed)
		connections = append(connections, entry)
	}
	s.closed = true
	hub := s.hub
	s.mu.Unlock()
	defer close(s.closeDone)

	// Cancel every request before closing any potentially blocking resource.
	for _, entry := range connections {
		entry.cancel()
	}
	for _, entry := range connections {
		// Graceful Hy2 Close queues a FIN; Abort also releases flow-controlled writes.
		abortOrClose(entry.conn)()
	}
	var errs []interface{}
	if hub != nil {
		if err := hub.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	// A Listen already in progress must close its rejected hub before Done.
	s.starting.Wait()
	if len(errs) > 0 {
		return errors.New("failed to close all resources").Base(errors.New(serial.Concat(errs...)))
	}
	return nil
}

func (s *streamOwnership) close() error {
	err := s.stop()
	s.running.Wait()
	return err
}

type tcpWorker struct {
	instanceID      string
	address         net.Address
	port            net.Port
	proxy           proxy.Inbound
	stream          *internet.MemoryStreamConfig
	recvOrigDest    bool
	tag             string
	dispatcher      routing.Dispatcher
	sniffingRequest session.SniffingRequest
	uplinkCounter   stats.Counter
	downlinkCounter stats.Counter

	ownership streamOwnership

	ctx context.Context
}

func getTProxyType(s *internet.MemoryStreamConfig) internet.SocketConfig_TProxyMode {
	if s == nil || s.SocketSettings == nil {
		return internet.SocketConfig_Off
	}
	return s.SocketSettings.Tproxy
}

func (w *tcpWorker) isLoopback(ctx context.Context, dest net.Destination) bool {
	if w.address == net.AnyIP || w.address == net.AnyIPv6 {
		return dest.Port.Value() == w.port.Value() && IsLocal(dest.Address.IP())
	}
	// Accepted TPROXY sockets can report the original destination as LocalAddr.
	// Only the listening socket identifies this inbound's own endpoint.
	addr := w.ownership.listenerAddr(ctx)
	return addr != nil && addr.String() == dest.NetAddr()
}

func (w *tcpWorker) callback(conn stat.Connection) {
	ctx, entry := w.ownership.accept(w.ctx, conn)
	if entry == nil {
		return
	}
	go func() {
		defer w.ownership.retire(entry)
		bound := &boundDispatcher{Dispatcher: w.dispatcher, entry: entry}
		bound.manager, _ = w.proxy.(proxy.UserManager)
		w.process(ctx, conn, bound)
	}()
}

func (w *tcpWorker) process(ctx context.Context, conn stat.Connection, dispatcher routing.Dispatcher) {
	sid := session.NewID()
	ctx = c.ContextWithID(ctx, sid)

	outbounds := []*session.Outbound{{}}
	if w.recvOrigDest {
		var dest net.Destination
		switch getTProxyType(w.stream) {
		case internet.SocketConfig_Redirect:
			d, err := tcp.GetOriginalDestination(conn)
			if err != nil {
				errors.LogInfoInner(ctx, err, "failed to get original destination")
			} else {
				dest = d
			}
		case internet.SocketConfig_TProxy:
			dest = net.DestinationFromAddr(conn.LocalAddr())
		}

		if dest.IsValid() {
			// Check if try to connect to this inbound itself (can cause loopback)
			if w.isLoopback(ctx, dest) {
				errors.LogError(ctx, errors.New("loopback connection detected"))
				return
			}
			outbounds[0].Target = dest
		}
	}
	ctx = session.ContextWithOutbounds(ctx, outbounds)

	if w.uplinkCounter != nil || w.downlinkCounter != nil {
		conn = &stat.CounterConnection{
			Connection:   conn,
			ReadCounter:  w.uplinkCounter,
			WriteCounter: w.downlinkCounter,
		}
	}
	ctx = session.ContextWithInbound(ctx, &session.Inbound{
		Source:     net.DestinationFromAddr(conn.RemoteAddr()),
		Local:      net.DestinationFromAddr(conn.LocalAddr()),
		Gateway:    net.TCPDestination(w.address, w.port),
		Tag:        w.tag,
		InstanceID: w.instanceID,
		OriginTag:  w.tag,
		Conn:       conn,
	})
	if bound, ok := dispatcher.(*boundDispatcher); ok {
		session.InboundFromContext(ctx).DispatchLifecycle = bound.entry
		session.InboundFromContext(ctx).LifecycleEpoch = w.ownership.epoch
	}

	content := new(session.Content)
	content.SniffingRequest = w.sniffingRequest
	ctx = session.ContextWithContent(ctx, content)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := w.proxy.Process(ctx, net.Network_TCP, conn, dispatcher); err != nil {
		errors.LogInfoInner(ctx, err, "connection ends")
	}
}

func (w *tcpWorker) Proxy() proxy.Inbound {
	return w.proxy
}

func (w *tcpWorker) Start() error {
	if !w.ownership.beginStart() {
		return errors.New("TCP worker is closed")
	}
	defer w.ownership.finishStart()
	ctx := context.Background()

	if v, ok := w.proxy.(*hysteria_proxy.Server); ok {
		ctx = hysteria.ContextWithValidator(ctx, v.HysteriaInboundValidator())
	}

	hub, err := internet.ListenTCP(ctx, w.address, w.port, w.stream, func(conn stat.Connection) {
		w.callback(conn)
	})
	if err != nil {
		return errors.New("failed to listen TCP on ", w.port).Base(err)
	}
	if !w.ownership.publish(hub) {
		hub.Close()
		return errors.New("TCP worker closed during listen")
	}
	return nil
}

func (w *tcpWorker) Close() error {
	return w.ownership.close()
}

func (w *tcpWorker) stop() error { return w.ownership.stop() }
func (w *tcpWorker) wait()       { w.ownership.running.Wait() }

func (w *tcpWorker) Port() net.Port {
	return w.port
}

type udpConn struct {
	lastActivityTime int64 // in seconds
	reader           buf.Reader
	writer           buf.Writer
	output           func([]byte) (int, error)
	remote           net.Addr
	local            net.Addr
	done             *done.Instance
	uplink           stats.Counter
	downlink         stats.Counter
	ctx              context.Context
	cancel           context.CancelFunc
}

func (c *udpConn) updateActivity() {
	atomic.StoreInt64(&c.lastActivityTime, time.Now().Unix())
}

// ReadMultiBuffer implements buf.Reader
func (c *udpConn) ReadMultiBuffer() (buf.MultiBuffer, error) {
	mb, err := c.reader.ReadMultiBuffer()
	if err != nil {
		return nil, err
	}
	c.updateActivity()

	if c.uplink != nil {
		c.uplink.Add(int64(mb.Len()))
	}

	return mb, nil
}

func (c *udpConn) Read(buf []byte) (int, error) {
	panic("not implemented")
}

// Write implements io.Writer.
func (c *udpConn) Write(buf []byte) (int, error) {
	n, err := c.output(buf)
	if c.downlink != nil {
		c.downlink.Add(int64(n))
	}
	if err == nil {
		c.updateActivity()
	}
	return n, err
}

func (c *udpConn) Close() error {
	if c.cancel != nil {
		c.cancel()
	}
	common.Must(c.done.Close())
	common.Interrupt(c.reader)
	common.Must(common.Close(c.writer))
	return nil
}

func (c *udpConn) RemoteAddr() net.Addr {
	return c.remote
}

func (c *udpConn) LocalAddr() net.Addr {
	return c.local
}

func (*udpConn) SetDeadline(time.Time) error {
	return nil
}

func (*udpConn) SetReadDeadline(time.Time) error {
	return nil
}

func (*udpConn) SetWriteDeadline(time.Time) error {
	return nil
}

type connID struct {
	src  net.Destination
	dest net.Destination
}

type udpWorker struct {
	sync.RWMutex
	instanceID string

	proxy           proxy.Inbound
	hub             *udp.Hub
	address         net.Address
	port            net.Port
	tag             string
	stream          *internet.MemoryStreamConfig
	dispatcher      routing.Dispatcher
	sniffingRequest session.SniffingRequest
	uplinkCounter   stats.Counter
	downlinkCounter stats.Counter

	checker    *task.Periodic
	activeConn map[connID]*udpConn
	closed     bool

	ctx  context.Context
	cone bool
}

func (w *udpWorker) getConnection(id connID) (*udpConn, bool) {
	w.Lock()
	defer w.Unlock()
	if w.closed {
		return nil, false
	}

	if conn, found := w.activeConn[id]; found && !conn.done.Done() {
		conn.updateActivity()
		return conn, true
	}

	pReader, pWriter := pipe.New(pipe.DiscardOverflow(), pipe.WithSizeLimit(16*1024))
	ctx, cancel := context.WithCancel(w.ctx)
	conn := &udpConn{
		ctx:    ctx,
		cancel: cancel,
		reader: pReader,
		writer: pWriter,
		output: func(b []byte) (int, error) {
			return w.hub.WriteTo(b, id.src)
		},
		remote: &net.UDPAddr{
			IP:   id.src.Address.IP(),
			Port: int(id.src.Port),
		},
		local: &net.UDPAddr{
			IP:   w.address.IP(),
			Port: int(w.port),
		},
		done:     done.New(),
		uplink:   w.uplinkCounter,
		downlink: w.downlinkCounter,
	}
	w.activeConn[id] = conn

	conn.updateActivity()
	return conn, false
}

func (w *udpWorker) callback(b *buf.Buffer, source net.Destination, originalDest net.Destination) {
	id := connID{
		src: source,
	}
	if originalDest.IsValid() {
		if !w.cone {
			id.dest = originalDest
		}
		b.UDP = &originalDest
	}
	conn, existing := w.getConnection(id)
	if conn == nil {
		b.Release()
		return
	}

	// payload will be discarded in pipe is full.
	conn.writer.WriteMultiBuffer(buf.MultiBuffer{b})

	if !existing {
		if err := w.checker.Start(); err != nil {
			conn.Close()
			w.removeConn(id, conn)
			return
		}
		// Start executes clean synchronously, so it cannot hold the worker lock.
		// Close may have raced with Start; never leave a restarted timer behind.
		w.RLock()
		closed := w.closed
		w.RUnlock()
		if closed {
			w.checker.Close()
			return
		}

		go func() {
			ctx := conn.ctx
			sid := session.NewID()
			ctx = c.ContextWithID(ctx, sid)

			outbounds := []*session.Outbound{{}}
			if originalDest.IsValid() {
				outbounds[0].Target = originalDest
			}
			ctx = session.ContextWithOutbounds(ctx, outbounds)
			local := net.DestinationFromAddr(w.hub.Addr())
			if local.Address == net.AnyIP || local.Address == net.AnyIPv6 {
				if source.Address.Family().IsIPv4() {
					local.Address = net.AnyIP
				} else if source.Address.Family().IsIPv6() {
					local.Address = net.AnyIPv6
				}
			}

			ctx = session.ContextWithInbound(ctx, &session.Inbound{
				Source:     source,
				Local:      local, // Due to some limitations, in UDP connections, localIP is always equal to listen interface IP
				Gateway:    net.UDPDestination(w.address, w.port),
				Tag:        w.tag,
				InstanceID: w.instanceID,
				OriginTag:  w.tag,
			})
			content := new(session.Content)
			content.SniffingRequest = w.sniffingRequest
			ctx = session.ContextWithContent(ctx, content)
			if err := w.proxy.Process(ctx, net.Network_UDP, conn, w.dispatcher); err != nil {
				errors.LogInfoInner(ctx, err, "connection ends")
			}
			conn.Close()
			w.removeConn(id, conn)
		}()
	}
}

func (w *udpWorker) removeConn(id connID, conn *udpConn) {
	w.Lock()
	if w.activeConn[id] == conn {
		delete(w.activeConn, id)
	}
	w.Unlock()
}

func (w *udpWorker) handlePackets() {
	receive := w.hub.Receive()
	for payload := range receive {
		w.callback(payload.Payload, payload.Source, payload.Target)
	}
}

func (w *udpWorker) clean() error {
	nowSec := time.Now().Unix()
	w.Lock()

	if w.closed || len(w.activeConn) == 0 {
		w.Unlock()
		return errors.New("no more connections. stopping...")
	}

	var expired []*udpConn
	for addr, conn := range w.activeConn {
		if nowSec-atomic.LoadInt64(&conn.lastActivityTime) > 2*60 {
			delete(w.activeConn, addr)
			expired = append(expired, conn)
		}
	}

	if len(w.activeConn) == 0 {
		w.activeConn = make(map[connID]*udpConn, 16)
	}
	w.Unlock()
	for _, conn := range expired {
		conn.Close()
	}

	return nil
}

func (w *udpWorker) Start() error {
	w.activeConn = make(map[connID]*udpConn, 16)
	ctx := context.Background()
	h, err := udp.ListenUDP(ctx, w.address, w.port, w.stream, udp.HubCapacity(256))
	if err != nil {
		return err
	}

	w.cone = w.ctx.Value("cone").(bool)

	w.checker = &task.Periodic{
		Interval: time.Minute,
		Execute:  w.clean,
	}

	w.hub = h
	go w.handlePackets()
	return nil
}

func (w *udpWorker) Close() error {
	w.Lock()
	if w.closed {
		w.Unlock()
		return nil
	}
	w.closed = true
	connections := w.activeConn
	w.activeConn = nil
	w.Unlock()

	var errs []interface{}
	for _, conn := range connections {
		conn.Close()
	}

	if w.hub != nil {
		if err := w.hub.Close(); err != nil {
			errs = append(errs, err)
		}
	}

	if w.checker != nil {
		if err := w.checker.Close(); err != nil {
			errs = append(errs, err)
		}
	}

	if len(errs) > 0 {
		return errors.New("failed to close all resources").Base(errors.New(serial.Concat(errs...)))
	}
	return nil
}

func (w *udpWorker) Port() net.Port {
	return w.port
}

func (w *udpWorker) Proxy() proxy.Inbound {
	return w.proxy
}

type dsWorker struct {
	instanceID      string
	address         net.Address
	proxy           proxy.Inbound
	stream          *internet.MemoryStreamConfig
	tag             string
	dispatcher      routing.Dispatcher
	sniffingRequest session.SniffingRequest
	uplinkCounter   stats.Counter
	downlinkCounter stats.Counter

	ownership streamOwnership

	ctx context.Context
}

func (w *dsWorker) callback(conn stat.Connection) {
	ctx, entry := w.ownership.accept(w.ctx, conn)
	if entry == nil {
		return
	}
	go func() {
		defer w.ownership.retire(entry)
		bound := &boundDispatcher{Dispatcher: w.dispatcher, entry: entry}
		bound.manager, _ = w.proxy.(proxy.UserManager)
		w.processWithDispatcher(ctx, conn, bound)
	}()
}

func (w *dsWorker) process(ctx context.Context, conn stat.Connection) {
	w.processWithDispatcher(ctx, conn, w.dispatcher)
}

func (w *dsWorker) processWithDispatcher(ctx context.Context, conn stat.Connection, dispatcher routing.Dispatcher) {
	sid := session.NewID()
	ctx = c.ContextWithID(ctx, sid)

	if w.uplinkCounter != nil || w.downlinkCounter != nil {
		conn = &stat.CounterConnection{
			Connection:   conn,
			ReadCounter:  w.uplinkCounter,
			WriteCounter: w.downlinkCounter,
		}
	}
	ctx = session.ContextWithInbound(ctx, &session.Inbound{
		Source:     net.DestinationFromAddr(conn.RemoteAddr()),
		Local:      net.DestinationFromAddr(conn.LocalAddr()),
		Gateway:    net.UnixDestination(w.address),
		Tag:        w.tag,
		InstanceID: w.instanceID,
		OriginTag:  w.tag,
		Conn:       conn,
	})
	if bound, ok := dispatcher.(*boundDispatcher); ok {
		session.InboundFromContext(ctx).DispatchLifecycle = bound.entry
		session.InboundFromContext(ctx).LifecycleEpoch = w.ownership.epoch
	}

	content := new(session.Content)
	content.SniffingRequest = w.sniffingRequest
	ctx = session.ContextWithContent(ctx, content)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := w.proxy.Process(ctx, net.Network_UNIX, conn, dispatcher); err != nil {
		errors.LogInfoInner(ctx, err, "connection ends")
	}
}

func (w *dsWorker) Proxy() proxy.Inbound {
	return w.proxy
}

func (w *dsWorker) Port() net.Port {
	return net.Port(0)
}

func (w *dsWorker) Start() error {
	if !w.ownership.beginStart() {
		return errors.New("Unix worker is closed")
	}
	defer w.ownership.finishStart()
	ctx := context.Background()
	hub, err := internet.ListenUnix(ctx, w.address, w.stream, func(conn stat.Connection) {
		w.callback(conn)
	})
	if err != nil {
		return errors.New("failed to listen Unix Domain Socket on ", w.address).Base(err)
	}
	if !w.ownership.publish(hub) {
		hub.Close()
		return errors.New("Unix worker closed during listen")
	}
	return nil
}

func (w *dsWorker) Close() error {
	return w.ownership.close()
}

func (w *dsWorker) stop() error { return w.ownership.stop() }
func (w *dsWorker) wait()       { w.ownership.running.Wait() }

func IsLocal(ip net.IP) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, addr := range addrs {
		if ipnet, ok := addr.(*net.IPNet); ok {
			if ipnet.IP.Equal(ip) {
				return true
			}
		}
	}
	return false
}
