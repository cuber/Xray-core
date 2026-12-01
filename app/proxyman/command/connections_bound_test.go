package command

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	proxyman_inbound "github.com/xtls/xray-core/app/proxyman/inbound"
	"github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/features/inbound"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type connectionBoundLogger struct {
	mu       sync.Mutex
	messages []string
}

func (l *connectionBoundLogger) Handle(message log.Message) {
	l.mu.Lock()
	l.messages = append(l.messages, message.String())
	l.mu.Unlock()
}

func (*connectionBoundLogger) Severity() log.Severity { return log.Severity_Debug }

func (l *connectionBoundLogger) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.messages...)
}

func connectionBoundAuditLog(t *testing.T) *connectionBoundLogger {
	t.Helper()
	level := log.GetSeverity()
	l := new(connectionBoundLogger)
	log.RegisterHandler(l)
	t.Cleanup(func() { log.ReplaceWithSeverityLogger(level) })
	return l
}

type connectionBoundProvider struct {
	inbound.Handler
	entered  chan struct{}
	release  chan struct{}
	finished chan struct{}
	calls    atomic.Uint32
}

func (*connectionBoundProvider) Tag() string { return "bounded.example.test" }
func (*connectionBoundProvider) Connections() proxyman_inbound.Connections {
	return proxyman_inbound.Connections{}
}

func (p *connectionBoundProvider) CloseConnections(func(string) bool, time.Duration) (proxyman_inbound.ConnectionCounts, uint64) {
	p.calls.Add(1)
	close(p.entered)
	<-p.release
	defer close(p.finished)
	return proxyman_inbound.ConnectionCounts{UDPSessions: 1}, 0
}

// Test the server body as well as transport deadlines: a gRPC client returning
// DeadlineExceeded alone does not prove that its server stopped waiting.
func TestCloseConnectionsContextBound(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		name := "cancel"
		if deadline {
			name = "deadline"
		}
		t.Run(name, func(t *testing.T) {
			audit := connectionBoundAuditLog(t)
			synctest.Test(t, func(t *testing.T) {
				p := &connectionBoundProvider{entered: make(chan struct{}), release: make(chan struct{}), finished: make(chan struct{})}
				s := &handlerServer{ihm: &userRouteInbounds{handler: p}}
				ctx, cancel := context.WithCancel(context.Background())
				want := codes.Canceled
				if deadline {
					cancel()
					ctx, cancel = context.WithTimeout(context.Background(), time.Millisecond)
					want = codes.DeadlineExceeded
				}
				defer cancel()
				done := make(chan error, 1)
				go func() {
					_, err := s.CloseConnections(ctx, &CloseConnectionsRequest{
						Users: []string{"alice@example.test"}, ExcludeUsers: []string{"bystander@example.test"},
						Tags: []string{p.Tag()}, Reason: "audit-context",
					})
					done <- err
				}()
				<-p.entered
				if deadline {
					time.Sleep(2 * time.Millisecond)
				} else {
					cancel()
				}
				synctest.Wait()
				returned := false
				select {
				case err := <-done:
					returned = true
					if status.Code(err) != want {
						t.Errorf("server returned %v, want %v", err, want)
					}
				default:
					t.Error("server stayed blocked on a provider after RPC cancellation")
				}
				if p.calls.Load() != 1 {
					t.Error("cancel duplicated or skipped an already started close")
				}
				close(p.release)
				<-p.finished
				if !returned {
					<-done
				}
				synctest.Wait()
				messages := audit.snapshot()
				if len(messages) != 1 {
					t.Errorf("canceled operation must audit exactly once, got %q", messages)
				} else {
					for _, part := range []string{"CloseConnections (audit-context)", "users alice@example.test except bystander@example.test", "on " + p.Tag(), "already-started closes continue", "results unknown"} {
						if !strings.Contains(messages[0], part) {
							t.Errorf("cancellation audit missing %q: %s", part, messages[0])
						}
					}
					if strings.Contains(messages[0], "closed tcp") || strings.Contains(messages[0], "pending 0") {
						t.Error("cancellation audit fabricated completed counts")
					}
				}
			})
		})
	}
}

func TestCloseConnectionsAlreadyCanceledDoesNotStart(t *testing.T) {
	audit := connectionBoundAuditLog(t)
	p := &connectionBoundProvider{entered: make(chan struct{}), release: make(chan struct{}), finished: make(chan struct{})}
	close(p.release)
	s := &handlerServer{ihm: &userRouteInbounds{handler: p}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.CloseConnections(ctx, &CloseConnectionsRequest{Users: []string{"alice@example.test"}}); status.Code(err) != codes.Canceled {
		t.Fatalf("already canceled request: %v", err)
	}
	if p.calls.Load() != 0 {
		t.Fatal("already canceled request started a mutation")
	}
	if messages := audit.snapshot(); len(messages) != 0 {
		t.Fatalf("zero-start canceled request fabricated an operation audit: %q", messages)
	}
}

func TestCloseConnectionsSuccessAuditsOnce(t *testing.T) {
	audit := connectionBoundAuditLog(t)
	p := &connectionBoundProvider{entered: make(chan struct{}), release: make(chan struct{}), finished: make(chan struct{})}
	close(p.release)
	s := &handlerServer{ihm: &userRouteInbounds{handler: p}}
	response, err := s.CloseConnections(context.Background(), &CloseConnectionsRequest{
		AllUsers: true, ExcludeUsers: []string{"bystander@example.test"}, Tags: []string{p.Tag()}, Reason: "audit-success",
	})
	if err != nil || len(response.GetInbounds()) != 1 || response.Inbounds[0].Closed.UdpSessions != 1 || p.calls.Load() != 1 {
		t.Fatalf("successful close: %v %v", response, err)
	}
	<-p.finished
	messages := audit.snapshot()
	if len(messages) != 1 {
		t.Fatalf("successful operation must audit exactly once: %q", messages)
	}
	for _, part := range []string{"CloseConnections (audit-success)", "all users except bystander@example.test", "on " + p.Tag(), "closed tcp 0", "udp sessions 1", "pending 0"} {
		if !strings.Contains(messages[0], part) {
			t.Errorf("success audit missing %q: %s", part, messages[0])
		}
	}
	if strings.Contains(messages[0], "results unknown") {
		t.Error("successful operation was logged as ambiguous")
	}
}
