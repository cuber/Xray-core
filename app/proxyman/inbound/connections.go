package inbound

import (
	"strings"
	"sync/atomic"
	"time"

	"github.com/xtls/xray-core/common/mux"
	"github.com/xtls/xray-core/proxy"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/stat"
)

// ConnectionCounts are an inbound's live objects, or one user's (Core spec026 R2).
type ConnectionCounts struct {
	TCP             uint64
	MuxCoolCarriers uint64
	SingMuxCarriers uint64
	Hy2Connections  uint64
	Hy2Streams      uint64
	Hy2UDPSessions  uint64
	UDPSessions     uint64
}

func (c *ConnectionCounts) addEntry(e *acceptedConnection) {
	switch e.kind {
	case connHy2Stream:
		c.Hy2Streams++
	case connHy2UDP:
		c.Hy2UDPSessions++
	default:
		c.TCP++
		switch mux.Carrier(e.carrier.Load()) {
		case mux.MuxCoolCarrier:
			c.MuxCoolCarriers++
		case mux.SingMuxCarrier:
			c.SingMuxCarriers++
		}
	}
}

// UserConnections is one user's row, under the email as first bound.
type UserConnections struct {
	Email string
	ConnectionCounts
}

// Connections is an inbound's report. Users is keyed by lowercased email.
type Connections struct {
	Counts              ConnectionCounts
	Unbound             uint64
	Closing             uint64
	Users               map[string]*UserConnections
	ClosingUsers        map[string]uint64
	CloseStateAvailable bool
}

func (h *AlwaysOnInboundHandler) InboundInstanceID() string { return h.instanceID }

// ConnectionsWithClosing joins registries only when no ownership transition
// crossed the read. A busy or unsupported registry never implies zero work.
func (h *AlwaysOnInboundHandler) ConnectionsWithClosing() Connections {
	_, managed := h.proxy.(proxy.UserManager)
	managed = managed && len(h.workers) > 0
	for _, worker := range h.workers {
		switch worker.(type) {
		case *tcpWorker, *dsWorker, *udpWorker:
		default:
			managed = false
		}
		if _, rawUDP := worker.(*udpWorker); rawUDP {
			if _, tracked := h.proxy.(userSessions); !tracked {
				managed = false
			}
		}
	}
	for range 4 {
		version, ready := h.epoch.SnapshotVersion()
		if !ready {
			continue
		}
		r := h.Connections()
		r.ClosingUsers = make(map[string]uint64)
		for _, owner := range h.streamOwners() {
			for _, entry := range owner.entries() {
				if entry.closing.Load() {
					r.ClosingUsers[entry.user()]++
				}
			}
		}
		add := func(users map[string]uint64) {
			for user, count := range users {
				r.ClosingUsers[user] += count
			}
		}
		if h.stream != nil {
			add(h.stream.QuicStats.ClosingUsers())
		}
		if p, ok := h.proxy.(userSessions); ok {
			add(p.ClosingUserSessions())
		}
		add(mux.XUDPClosingUsers(h.epoch))
		if h.epoch.Unchanged(version) {
			r.CloseStateAvailable = managed
			return r
		}
	}
	return h.Connections()
}

func (r *Connections) user(email string) *ConnectionCounts {
	key := strings.ToLower(email)
	row, ok := r.Users[key]
	if !ok {
		row = &UserConnections{Email: email}
		r.Users[key] = row
	}
	return &row.ConnectionCounts
}

// userSessionReporter preserves live reporting independently of close capability.
type userSessionReporter interface {
	UserSessions() map[string]uint64
}

// userSessions owns the complete UDP claim/closing contract (SS-2022 multi-user).
// Claim publishes closing synchronously; returned callbacks must not run under
// registry locks and remain visible until I/O and owned work finish.
type userSessions interface {
	userSessionReporter
	ClosingUserSessions() map[string]uint64
	ClaimUserSessions(match func(email string) bool) []func()
}

func (h *AlwaysOnInboundHandler) streamOwners() []*streamOwnership {
	var workers []*streamOwnership
	for _, w := range h.workers {
		switch w := w.(type) {
		case *tcpWorker:
			workers = append(workers, &w.ownership)
		case *dsWorker:
			workers = append(workers, &w.ownership)
		}
	}
	return workers
}

// Connections reports the inbound's live objects. Locks are held only to copy entries.
func (h *AlwaysOnInboundHandler) Connections() Connections {
	r := Connections{Users: make(map[string]*UserConnections)}
	for _, owner := range h.streamOwners() {
		for _, e := range owner.entries() {
			if e.closing.Load() {
				r.Closing++
				continue
			}
			r.Counts.addEntry(e)
			email := e.user()
			if email == "" {
				r.Unbound++
				continue
			}
			r.user(email).addEntry(e)
		}
	}
	if h.stream != nil {
		users, closing := h.stream.QuicStats.Census()
		r.Closing += closing
		for user, n := range users {
			r.Counts.Hy2Connections += n
			if user == "" {
				r.Unbound += n
				continue
			}
			r.user(user).Hy2Connections += n
		}
	}
	if p, ok := h.proxy.(userSessionReporter); ok {
		for email, n := range p.UserSessions() {
			r.Counts.UDPSessions += n
			r.user(email).UDPSessions += n
		}
	}
	return r
}

// CloseConnections closes the objects of the users that match selects (Core spec026 R3): stream
// entries are canceled, then closed; QUIC connections and UDP sessions are closed. Closes run
// concurrently outside every lock; those still running after bound are pending.
func (h *AlwaysOnInboundHandler) CloseConnections(match func(email string) bool, bound time.Duration) (closed ConnectionCounts, pending uint64) {
	var closers []func()
	for _, owner := range h.streamOwners() {
		for _, e := range owner.claim(match) {
			closed.addEntry(e)
			e.cancel()
			closers = append(closers, func() {
				defer owner.closedEntry(e)
				abortOrClose(e.conn)()
			})
		}
	}
	if h.stream != nil {
		for _, c := range h.stream.QuicStats.Claim(match) {
			closed.Hy2Connections++
			qc := c.(internet.QuicCloser)
			closers = append(closers, func() {
				defer h.stream.QuicStats.CloseFinished(c)
				qc.CloseByControl("closed by control plane")
			})
		}
	}
	if p, ok := h.proxy.(userSessions); ok {
		claimed := p.ClaimUserSessions(match)
		closed.UDPSessions = uint64(len(claimed))
		closers = append(closers, claimed...)
	}
	closers = append(closers, mux.ClaimXUDPUsers(h.epoch, match)...)
	return closed, closeBounded(closers, bound)
}

// aborter is a connection whose Close may leave a blocked Write waiting: a Hy2 stream, which Abort resets both ways.
type aborter interface {
	Abort() error
}

// abortOrClose ends a connection so that no Read or Write on it stays blocked. Closing a socket does that; a Hy2
// stream needs Abort, since its Close only queues a FIN behind data the peer may never take.
func abortOrClose(conn stat.Connection) func() {
	if a, ok := conn.(aborter); ok {
		return func() { a.Abort() }
	}
	return func() { conn.Close() }
}

// closeBounded runs every close at once and returns how many were still running after bound.
func closeBounded(closers []func(), bound time.Duration) uint64 {
	if len(closers) == 0 {
		return 0
	}
	var left atomic.Int64
	left.Store(int64(len(closers)))
	done := make(chan struct{})
	for _, c := range closers {
		go func() {
			c()
			if left.Add(-1) == 0 {
				close(done)
			}
		}()
	}
	timer := time.NewTimer(bound)
	defer timer.Stop()
	select {
	case <-done:
		return 0
	case <-timer.C:
		return uint64(max(left.Load(), 0))
	}
}
