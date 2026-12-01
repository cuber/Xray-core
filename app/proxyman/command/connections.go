package command

import (
	"context"
	"sort"
	"strings"
	"time"

	proxyman_inbound "github.com/xtls/xray-core/app/proxyman/inbound"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/features/inbound"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// maxConnectionUserRows bounds the user rows of one inbound (spec026 R2).
const maxConnectionUserRows = 4096

// closeBound is how long CloseConnections waits for the closes it started (spec026 R3).
const closeBound = 2 * time.Second

// connectionsProvider is an inbound handler with a connection registry (spec026).
type connectionsProvider interface {
	Connections() proxyman_inbound.Connections
	CloseConnections(match func(email string) bool, bound time.Duration) (proxyman_inbound.ConnectionCounts, uint64)
}

// selectInbounds resolves tags to handlers, every handler for none; an unknown tag fails the call.
func (s *handlerServer) selectInbounds(ctx context.Context, tags []string) ([]inbound.Handler, error) {
	if len(tags) == 0 {
		return s.ihm.ListHandlers(ctx), nil
	}
	var handlers []inbound.Handler
	seen := make(map[string]bool)
	for _, tag := range tags {
		if seen[tag] {
			continue
		}
		seen[tag] = true
		h, err := s.ihm.GetHandler(ctx, tag)
		if err != nil {
			return nil, status.Error(codes.NotFound, "no inbound "+tag)
		}
		handlers = append(handlers, h)
	}
	return handlers, nil
}

func emailSet(emails []string) map[string]bool {
	set := make(map[string]bool, len(emails))
	for _, e := range emails {
		if e != "" {
			set[strings.ToLower(e)] = true
		}
	}
	return set
}

func connectionCounts(c proxyman_inbound.ConnectionCounts) *ConnectionCounts {
	return &ConnectionCounts{
		Tcp:             c.TCP,
		MuxCoolCarriers: c.MuxCoolCarriers,
		SingMuxCarriers: c.SingMuxCarriers,
		Hy2Connections:  c.Hy2Connections,
		Hy2Streams:      c.Hy2Streams,
		Hy2UdpSessions:  c.Hy2UDPSessions,
		UdpSessions:     c.UDPSessions,
	}
}

// GetConnections reports each selected inbound's live objects, and with user_rows each user's
// (spec026 R2). It is read only.
func (s *handlerServer) GetConnections(ctx context.Context, request *GetConnectionsRequest) (*GetConnectionsResponse, error) {
	only := emailSet(request.Users)
	if request.IncludeClosingUsers && (!request.UserRows || len(only) > 128 || len(request.Users) > 0 && len(only) == 0) {
		return nil, status.Error(codes.InvalidArgument, "closing users require user_rows and at most 128 non-empty user keys")
	}
	handlers, err := s.selectInbounds(ctx, request.Tags)
	if err != nil {
		return nil, err
	}
	response := &GetConnectionsResponse{}
	if s.s != nil {
		response.InstanceId = s.s.ControlInstanceID()
	}
	for _, h := range handlers {
		row := &InboundConnections{Tag: h.Tag(), Counts: &ConnectionCounts{}}
		if id, ok := h.(interface{ InboundInstanceID() string }); ok {
			row.InboundInstanceId = id.InboundInstanceID()
		}
		if request.IncludeClosingUsers {
			row.CloseState = &ConnectionCloseState{}
		}
		if p, ok := h.(muxStatsProvider); ok {
			stats := p.MuxStats()
			row.MuxCoolStreams = stats.MuxCool.ActiveStreams
			row.SingMuxStreams = stats.SingMux.ActiveTCPStreams + stats.SingMux.ActiveUDPStreams
			row.SingMuxProtocols = stats.SingMux.ActiveCarriers
		}
		if p, ok := h.(connectionsProvider); ok {
			report := p.Connections()
			if request.IncludeClosingUsers {
				if joined, ok := h.(interface {
					ConnectionsWithClosing() proxyman_inbound.Connections
				}); ok {
					report = joined.ConnectionsWithClosing()
					row.CloseState.Available = report.CloseStateAvailable
					for user, count := range report.ClosingUsers {
						if len(only) > 0 && !only[strings.ToLower(user)] {
							continue
						}
						row.CloseState.Users = append(row.CloseState.Users, &ConnectionClosingUser{User: user, Objects: count})
					}
					sort.Slice(row.CloseState.Users, func(i, j int) bool { return row.CloseState.Users[i].User < row.CloseState.Users[j].User })
					if len(row.CloseState.Users) > maxConnectionUserRows {
						row.CloseState.Users = row.CloseState.Users[:maxConnectionUserRows]
						row.CloseState.Truncated = true
					}
				}
			}
			row.Counts = connectionCounts(report.Counts)
			row.Unbound = report.Unbound
			row.Closing = report.Closing
			if request.UserRows {
				for key, u := range report.Users {
					if len(only) > 0 && !only[key] {
						continue
					}
					row.Users = append(row.Users, &ConnectionUser{User: u.Email, Counts: connectionCounts(u.ConnectionCounts), RouteIdentity: protocol.DescribeUserRoute(u.Email)})
				}
				sort.Slice(row.Users, func(i, j int) bool { return row.Users[i].User < row.Users[j].User })
				if len(row.Users) > maxConnectionUserRows {
					row.Users = row.Users[:maxConnectionUserRows]
					row.Truncated = true
				}
			}
		}
		response.Inbounds = append(response.Inbounds, row)
	}
	sort.Slice(response.Inbounds, func(i, j int) bool { return response.Inbounds[i].Tag < response.Inbounds[j].Tag })
	return response, nil
}

// CloseConnections closes the selected users' live objects on the selected inbounds (spec026 R3).
// Arguments and tags are checked before anything closes.
func (s *handlerServer) CloseConnections(ctx context.Context, request *CloseConnectionsRequest) (*CloseConnectionsResponse, error) {
	users := emailSet(request.Users)
	switch {
	case request.AllUsers && len(users) > 0:
		return nil, status.Error(codes.InvalidArgument, "users and all_users are exclusive")
	case !request.AllUsers && len(users) == 0:
		return nil, status.Error(codes.InvalidArgument, "name users or set all_users")
	case request.AllUsers && len(request.Tags) == 0:
		return nil, status.Error(codes.InvalidArgument, "all_users requires tags")
	}
	handlers, err := s.selectInbounds(ctx, request.Tags)
	if err != nil {
		return nil, err
	}
	exclude := emailSet(request.ExcludeUsers)
	match := func(email string) bool {
		key := strings.ToLower(email)
		if exclude[key] {
			return false
		}
		return request.AllUsers || users[key]
	}
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	scope := "users " + strings.Join(request.Users, ",")
	if request.AllUsers {
		scope = "all users"
	}
	if len(request.ExcludeUsers) > 0 {
		scope += " except " + strings.Join(request.ExcludeUsers, ",")
	}
	tags := "every inbound"
	if len(request.Tags) > 0 {
		tags = strings.Join(request.Tags, ",")
	}

	type result struct {
		tag      string
		instance string
		closed   proxyman_inbound.ConnectionCounts
		pending  uint64
	}
	results := make(chan result, len(handlers))
	var started int
	for _, h := range handlers {
		p, ok := h.(connectionsProvider)
		if !ok {
			continue
		}
		started++
		go func() {
			closed, pending := p.CloseConnections(match, closeBound)
			var instance string
			if id, ok := h.(interface{ InboundInstanceID() string }); ok {
				instance = id.InboundInstanceID()
			}
			results <- result{tag: h.Tag(), instance: instance, closed: closed, pending: pending}
		}()
	}
	response := &CloseConnectionsResponse{}
	if s.s != nil {
		response.InstanceId = s.s.ControlInstanceID()
	}
	var total proxyman_inbound.ConnectionCounts
	var pending uint64
	for range started {
		var r result
		select {
		case r = <-results:
		case <-ctx.Done():
			// Claimed closes keep running. The buffered result channel lets
			// their providers finish even after this RPC stops waiting.
			errors.LogWarning(ctx, "CloseConnections (", request.Reason, "): ", scope, " on ", tags,
				": ", ctx.Err(), "; already-started closes continue; results unknown")
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		response.Inbounds = append(response.Inbounds, &InboundClosed{Tag: r.tag, Closed: connectionCounts(r.closed), Pending: r.pending, InboundInstanceId: r.instance})
		total.TCP += r.closed.TCP
		total.Hy2Connections += r.closed.Hy2Connections
		total.Hy2Streams += r.closed.Hy2Streams
		total.Hy2UDPSessions += r.closed.Hy2UDPSessions
		total.UDPSessions += r.closed.UDPSessions
		pending += r.pending
	}
	sort.Slice(response.Inbounds, func(i, j int) bool { return response.Inbounds[i].Tag < response.Inbounds[j].Tag })

	errors.LogWarning(ctx, "CloseConnections (", request.Reason, "): ", scope, " on ", tags, ": closed tcp ", total.TCP,
		", hy2 connections ", total.Hy2Connections, ", hy2 streams ", total.Hy2Streams, ", hy2 udp ", total.Hy2UDPSessions,
		", udp sessions ", total.UDPSessions, ", pending ", pending)
	return response, nil
}
