package internet

import (
	"sort"
	"sync"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
)

// MaxQuicConnectionRows bounds the connection rows of one handler's report (spec021 R3).
const MaxQuicConnectionRows = 256

// QuicCounters are the packet counters of QUIC connections (spec021 R3). Sent counts originals
// only; received counts processed packets, and duplicates received the ones dropped as such.
type QuicCounters struct {
	PacketsSent        uint64
	BytesSent          uint64
	PacketsReceived    uint64
	BytesReceived      uint64
	PacketsLost        uint64
	BytesLost          uint64
	SpuriousLosses     uint64
	PTOCount           uint64
	CopiesSent         uint64
	CopyBytesSent      uint64
	CopiesSkipped      uint64
	DuplicatesReceived uint64
}

func (c *QuicCounters) add(o QuicCounters) {
	c.PacketsSent += o.PacketsSent
	c.BytesSent += o.BytesSent
	c.PacketsReceived += o.PacketsReceived
	c.BytesReceived += o.BytesReceived
	c.PacketsLost += o.PacketsLost
	c.BytesLost += o.BytesLost
	c.SpuriousLosses += o.SpuriousLosses
	c.PTOCount += o.PTOCount
	c.CopiesSent += o.CopiesSent
	c.CopyBytesSent += o.CopyBytesSent
	c.CopiesSkipped += o.CopiesSkipped
	c.DuplicatesReceived += o.DuplicatesReceived
}

// QuicConnStats is one connection's RTT estimate and counters.
type QuicConnStats struct {
	SmoothedRTT time.Duration
	MinRTT      time.Duration
	LatestRTT   time.Duration
	RTTVariance time.Duration
	Counters    QuicCounters
	// Acknowledgment progress (quic-go fork spec002), for a Hy2 session pool's stall check (Core spec024 R5).
	PacketsAcked  uint64
	BytesInFlight uint64
}

// QuicConn is a QUIC connection as a transport registers it. Its value is the set's key.
type QuicConn interface {
	QuicStats() QuicConnStats
	Done() bool
	RemoteAddr() net.Addr
}

// QuicConnection is one live connection of a report.
type QuicConnection struct {
	Remote string
	User   string // an inbound connection's authenticated user, by email
	Age    time.Duration
	QuicConnStats
	QuicConnDetail
}

// QuicConnDetail is what a Hy2 session pool or relay listener adds to a connection's row (Core spec024 R7).
type QuicConnDetail struct {
	State       string // a pool connection: active, draining, spare or suspect
	StreamsOpen uint64
	Relay       []QuicRelayBinding
}

// QuicRelayBinding is one negotiated relay index of a connection.
type QuicRelayBinding struct {
	Index  uint32
	User   string // by email
	Status string
}

// QuicSessionReport is a Hy2 session owner's pool (Core spec024 R7).
type QuicSessionReport struct {
	Min, Max                         uint32
	Active, Draining, Spare, Suspect uint32
	StreamsOpen                      uint64
}

// QuicReport is what a QuicStatsSet reports.
type QuicReport struct {
	Totals            QuicCounters
	ConnectionsActive uint64
	ConnectionsTotal  uint64
	Connections       []QuicConnection
	Truncated         bool
	Session           *QuicSessionReport
}

// QuicStatsSet collects the QUIC connections built from one stream settings value: a handler's
// connections, whichever of its listeners or dialers made them. Its methods accept a nil set.
type QuicStatsSet struct {
	LifecycleEpoch *session.LifecycleEpoch
	mu             sync.Mutex
	closed         QuicCounters // the final counters of removed connections
	total          uint64
	conns          map[QuicConn]*quicConnEntry
	session        func() QuicSessionReport
}

type quicConnEntry struct {
	user          string
	start         time.Time
	detail        func() QuicConnDetail
	closing       bool // claimed by a CloseConnections call (Core spec026 R3)
	retired       bool
	closeFinished bool
}

// QuicCloser is a QuicConn that the control plane can close (Core spec026 R3).
type QuicCloser interface {
	CloseByControl(reason string) error
}

// SetDetail makes reports ask detail for the connection's row; detail must not take a lock that the
// data plane holds for long.
func (s *QuicStatsSet) SetDetail(c QuicConn, detail func() QuicConnDetail) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.conns[c]; ok {
		e.detail = detail
	}
}

// SetSession makes reports carry a session owner's pool.
func (s *QuicStatsSet) SetSession(session func() QuicSessionReport) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.session = session
	s.mu.Unlock()
}

// Add registers a new connection.
func (s *QuicStatsSet) Add(c QuicConn) {
	if s == nil {
		return
	}
	s.LifecycleEpoch.BeginMutation()
	defer s.LifecycleEpoch.EndMutation()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns == nil {
		s.conns = make(map[QuicConn]*quicConnEntry)
	}
	if _, ok := s.conns[c]; ok {
		return
	}
	s.conns[c] = &quicConnEntry{start: time.Now()}
	s.total++
}

// SetUser records the user an inbound connection authenticated as.
func (s *QuicStatsSet) SetUser(c QuicConn, user string) {
	if s == nil {
		return
	}
	s.LifecycleEpoch.BeginMutation()
	defer s.LifecycleEpoch.EndMutation()
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.conns[c]; ok {
		e.user = user
	}
}

// Remove folds a connection's counters into the totals and forgets it.
func (s *QuicStatsSet) Remove(c QuicConn) {
	if s == nil {
		return
	}
	stats := c.QuicStats()
	s.LifecycleEpoch.BeginMutation()
	defer s.LifecycleEpoch.EndMutation()
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.conns[c]
	if !ok || e.retired {
		return
	}
	e.retired = true
	if !e.closing || e.closeFinished {
		delete(s.conns, c)
	}
	s.closed.add(stats.Counters)
}

func (s *QuicStatsSet) CloseFinished(c QuicConn) {
	if s == nil {
		return
	}
	s.LifecycleEpoch.BeginMutation()
	defer s.LifecycleEpoch.EndMutation()
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.conns[c]; e != nil {
		e.closeFinished = true
		if e.retired {
			delete(s.conns, c)
		}
	}
}

func (s *QuicStatsSet) ClosingUsers() map[string]uint64 {
	users := make(map[string]uint64)
	if s == nil {
		return users
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.conns {
		if e.closing && e.user != "" {
			users[e.user]++
		}
	}
	return users
}

// Census counts the live connections by user, "" for those without one, and those being closed
// apart (Core spec026 R2).
func (s *QuicStatsSet) Census() (users map[string]uint64, closing uint64) {
	users = make(map[string]uint64)
	if s == nil {
		return users, 0
	}
	type live struct {
		conn    QuicConn
		user    string
		closing bool
	}
	s.mu.Lock()
	conns := make([]live, 0, len(s.conns))
	for c, e := range s.conns {
		conns = append(conns, live{conn: c, user: e.user, closing: e.closing})
	}
	s.mu.Unlock()
	for _, c := range conns {
		if c.closing {
			closing++
			continue
		}
		if c.conn.Done() {
			continue
		}
		users[c.user]++
	}
	return users, closing
}

// Claim marks the live connections whose user matches as closing and returns them, each a QuicCloser;
// a connection without a user, or claimed by another call, is left.
func (s *QuicStatsSet) Claim(match func(user string) bool) []QuicConn {
	if s == nil {
		return nil
	}
	s.LifecycleEpoch.BeginMutation()
	defer s.LifecycleEpoch.EndMutation()
	s.mu.Lock()
	defer s.mu.Unlock()
	var claimed []QuicConn
	for c, e := range s.conns {
		if _, ok := c.(QuicCloser); !ok || e.closing || e.user == "" || !match(e.user) || c.Done() {
			continue
		}
		e.closing = true
		claimed = append(claimed, c)
	}
	return claimed
}

// Report returns the totals since the set was created and, with rows, the live connections, oldest first.
// The lock is held only to copy the set; counters are read after.
func (s *QuicStatsSet) Report(rows bool) QuicReport {
	var r QuicReport
	if s == nil {
		return r
	}
	type live struct {
		conn QuicConn
		quicConnEntry
	}
	s.mu.Lock()
	r.Totals = s.closed
	r.ConnectionsTotal = s.total
	session := s.session
	conns := make([]live, 0, len(s.conns))
	for c, e := range s.conns {
		if e.retired {
			continue
		}
		conns = append(conns, live{conn: c, quicConnEntry: *e})
	}
	s.mu.Unlock()

	sort.Slice(conns, func(i, j int) bool { return conns[i].start.Before(conns[j].start) })
	now := time.Now()
	for _, c := range conns {
		stats := c.conn.QuicStats()
		r.Totals.add(stats.Counters)
		if c.conn.Done() {
			continue
		}
		r.ConnectionsActive++
		if !rows {
			continue
		}
		if len(r.Connections) == MaxQuicConnectionRows {
			r.Truncated = true
			continue
		}
		var remote string
		if addr := c.conn.RemoteAddr(); addr != nil {
			remote = addr.String()
		}
		row := QuicConnection{Remote: remote, User: c.user, Age: now.Sub(c.start), QuicConnStats: stats}
		if c.detail != nil {
			row.QuicConnDetail = c.detail()
		}
		r.Connections = append(r.Connections, row)
	}
	if session != nil {
		report := session()
		r.Session = &report
	}
	return r
}
