package command

import (
	"context"
	"testing"

	"github.com/xtls/xray-core/app/observatory"
	"github.com/xtls/xray-core/features/extension"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestGetProbeConfigUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name, kind, reason string
		observer           extension.Observatory
	}{
		{"absent", "none", "no_observer", nil},
		{"legacy", "legacy", "legacy_observer_not_supported", &observatory.Observer{}},
		{"unsupported", "unknown", "unsupported_observer", struct{ extension.Observatory }{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &service{observatory: tc.observer}
			value, err := s.GetProbeConfig(context.Background(), &GetProbeConfigRequest{})
			if err != nil || value.Config == nil || value.Config.Available || value.Config.Kind != tc.kind || value.Config.UnavailableReason != tc.reason || value.Config.Generation != nil || len(value.Config.Groups) != 0 || value.InstanceId != "" {
				t.Fatalf("unavailable = %v, error = %v", value, err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if value, err := s.GetProbeConfig(ctx, nil); value != nil || status.Code(err) != codes.Canceled {
				t.Fatalf("canceled = %v, %v", value, err)
			}
		})
	}
}
