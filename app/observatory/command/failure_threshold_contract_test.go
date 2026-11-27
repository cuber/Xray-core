package command_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/observatory/command"
	"github.com/xtls/xray-core/core"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// A started Core, real HTTP results and real gRPC. Responses are released one
// at a time so pending failures cannot be skipped by a polling race.
func TestFailureThresholdControlPlaneContract(t *testing.T) {
	for _, threshold := range []int{1, 3} {
		t.Run(fmt.Sprint(threshold), func(t *testing.T) {
			steps := make(chan int)
			requests := make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case requests <- struct{}{}:
				case <-r.Context().Done():
					return
				}
				select {
				case code := <-steps:
					w.WriteHeader(code)
				case <-r.Context().Done():
				}
			}))
			t.Cleanup(server.Close)
			port := unusedPort(t)
			ping := map[string]any{"destination": server.URL, "sampling": 25, "interval": "100ms", "timeout": "5s"}
			if threshold != 1 {
				ping["failureThreshold"] = threshold
			}
			config := map[string]any{
				"api": map[string]any{"tag": "api", "listen": fmt.Sprintf("127.0.0.1:%d", port), "services": []string{"ObservatoryService"}},
				"outbounds": []any{
					map[string]any{"tag": "probe", "protocol": "freedom"},
					map[string]any{"tag": "alias", "protocol": "freedom"},
				},
				"burstObservatory": map[string]any{
					"pingGroups": []any{map[string]any{"subjectSelector": []string{"probe"}, "pingConfig": ping}},
					"track":      []any{map[string]any{"probe": "probe", "outbounds": []string{"alias"}}},
				},
			}
			raw, err := json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			x, err := core.StartInstance("json", raw)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { x.Close() })
			conn, err := grpc.NewClient(fmt.Sprintf("127.0.0.1:%d", port), grpc.WithTransportCredentials(insecure.NewCredentials()))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { conn.Close() })
			client := command.NewObservatoryServiceClient(conn)
			release := func(code int) {
				t.Helper()
				select {
				case <-requests:
				case <-time.After(5 * time.Second):
					t.Fatal("probe did not reach HTTP endpoint")
				}
				select {
				case steps <- code:
				case <-time.After(5 * time.Second):
					t.Fatal("probe did not receive response")
				}
			}
			release(http.StatusNoContent) // Deliberately unrecorded cold handshake.
			for sample := 1; sample <= 4; sample++ {
				code := http.StatusServiceUnavailable
				if sample == 1 {
					code = http.StatusNoContent
				}
				release(code)
				eventually(t, "published sample", 3*time.Second, func() bool {
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					defer cancel()
					resp, err := client.GetOutboundStatus(ctx, &command.GetOutboundStatusRequest{})
					if err != nil || len(resp.GetStatus().GetStatus()) != 1 {
						return false
					}
					status := resp.Status.Status[0]
					if status.GetHealthPing().GetAll() != int64(sample) {
						return false
					}
					policy := status.GetHealthPing().GetFailurePolicy()
					alive := sample-1 < threshold
					if policy == nil || policy.Threshold != int32(threshold) || policy.ConsecutiveFailures != int32(sample-1) || policy.Pending != (alive && sample > 1) || status.Alive != alive || status.HealthPing.Fail != int64(sample-1) {
						t.Fatalf("sample %d: %v", sample, status)
					}
					track, err := client.GetTrack(ctx, &command.GetTrackRequest{})
					if err != nil || len(track.Groups) != 1 || track.Groups[0].ProbeStatus.GetHealthPing().GetFailurePolicy().GetThreshold() != int32(threshold) {
						t.Fatalf("track policy: %v, %v", track, err)
					}
					return true
				})
			}
		})
	}
}
