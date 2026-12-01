package command

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	proxyman_inbound "github.com/xtls/xray-core/app/proxyman/inbound"
	"github.com/xtls/xray-core/features/inbound"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type userRouteCensus struct {
	inbound.Handler
	report proxyman_inbound.Connections
}

func (*userRouteCensus) Tag() string                                            { return "entry" }
func (h *userRouteCensus) Connections() proxyman_inbound.Connections            { return h.report }
func (h *userRouteCensus) ConnectionsWithClosing() proxyman_inbound.Connections { return h.report }
func (*userRouteCensus) CloseConnections(func(string) bool, time.Duration) (proxyman_inbound.ConnectionCounts, uint64) {
	return proxyman_inbound.ConnectionCounts{}, 0
}

type userRouteInbounds struct {
	inbound.Manager
	handler inbound.Handler
}

func (m *userRouteInbounds) ListHandlers(context.Context) []inbound.Handler {
	return []inbound.Handler{m.handler}
}

func (m *userRouteInbounds) GetHandler(context.Context, string) (inbound.Handler, error) {
	return m.handler, nil
}

func TestUserRouteRowsBoundedAndExactPrincipalFilters(t *testing.T) {
	report := proxyman_inbound.Connections{Users: make(map[string]*proxyman_inbound.UserConnections), ClosingUsers: make(map[string]uint64), CloseStateAvailable: true}
	for i := range maxConnectionUserRows + 2 {
		user := fmt.Sprintf("user%05d@landing;mode=us", i)
		report.Users[user] = &proxyman_inbound.UserConnections{Email: user}
		report.ClosingUsers[user] = 1
	}
	const raw = " Alice@landing;mode=us"
	report.Users[strings.ToLower(raw)] = &proxyman_inbound.UserConnections{Email: raw}
	report.ClosingUsers[raw] = 2
	s := &handlerServer{ihm: &userRouteInbounds{handler: &userRouteCensus{report: report}}}
	request := &GetConnectionsRequest{UserRows: true, IncludeClosingUsers: true}
	response, err := s.GetConnections(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	row := response.Inbounds[0]
	if len(row.Users) != maxConnectionUserRows || !row.Truncated || len(row.CloseState.Users) != maxConnectionUserRows || !row.CloseState.Truncated {
		t.Fatal("independent row caps missing")
	}
	request.Users = []string{" ALICE@landing;mode=us"}
	response, err = s.GetConnections(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	row = response.Inbounds[0]
	if len(row.Users) != 1 || row.Users[0].User != raw || len(row.CloseState.Users) != 1 || row.CloseState.Users[0].Objects != 2 || row.Truncated || row.CloseState.Truncated {
		t.Fatalf("filter applied after cap or raw principal changed: %v", row)
	}
	request.Users = []string{"ALICE@landing;mode=us"}
	response, err = s.GetConnections(context.Background(), request)
	if err != nil || len(response.Inbounds[0].Users) != 0 || len(response.Inbounds[0].CloseState.Users) != 0 {
		t.Fatal("filter trimmed opaque principal bytes")
	}
	request.Users = nil
	for i := range 129 {
		request.Users = append(request.Users, fmt.Sprint(i))
	}
	if _, err := s.GetConnections(context.Background(), request); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("unbounded keys: %v", err)
	}
}
