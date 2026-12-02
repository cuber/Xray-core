package burst

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/observatory"
	"github.com/xtls/xray-core/features/outbound"
	"google.golang.org/protobuf/proto"
)

type configTestSelector struct {
	outbound.Manager
	tags []string
}

func (configTestSelector) GetHandler(string) outbound.Handler { return nil }

func (s configTestSelector) Select(selectors []string) []string {
	var tags []string
	for _, tag := range s.tags {
		for _, selector := range selectors {
			if strings.HasPrefix(tag, selector) {
				tags = append(tags, tag)
				break
			}
		}
	}
	return tags
}

func TestProbeConfigNormalizedDetached(t *testing.T) {
	groups := []*HealthPingGroup{{SubjectSelector: []string{"exit-"}, PingConfig: &HealthPingConfig{
		Destination: "https://example.invalid/check?token=credential", Http2: true, KeepAlive: true,
		ProbeOutboundTag: "transport", Timeout: int64(1250 * time.Millisecond),
		DestinationsByPrefix: map[string]string{"exit-special": "https://example.invalid/special?token=credential"},
	}}}
	o := &Observer{hpm: NewManager(context.Background(), nil, groups), ohm: configTestSelector{tags: []string{"exit-special", "exit-normal"}}}
	// Changing the startup proto does not change normalized active settings.
	groups[0].PingConfig.Destination = "https://example.invalid/not-loaded"
	value, err := o.ProbeConfig(context.Background())
	if err != nil || !value.GetAvailable() || len(value.Groups) != 1 {
		t.Fatalf("%v %v", value, err)
	}
	g := value.Groups[0]
	if g.TimeoutMs != 1250 || g.IntervalMs != 60000 || g.HttpMethod != "HEAD" || g.SamplingCount != 10 || g.FailureThreshold != 1 || g.Retry.InitialBackoffMs != 100 || !g.Http2 || !g.KeepAlive {
		t.Fatalf("effective defaults/presence lost: %v", g)
	}
	if strings.Contains(g.String(), "credential") || !strings.Contains(g.EffectiveDestinations["exit-special"], "/special") || g.ProbeOutboundTag != "transport" {
		t.Fatalf("unsafe or incorrect resolved settings: %v", g)
	}
	g.Selectors[0], g.DestinationsByPrefix["exit-special"] = "changed", "changed"
	if o.hpm.Groups()[0].Selector[0] != "exit-" || o.hpm.Groups()[0].Settings.DestinationsByPrefix["exit-special"] == "changed" {
		t.Fatal("returned snapshot aliases active policy")
	}
	if o.hpm.Groups()[0].Results != nil {
		t.Fatal("read RPC created measurement state")
	}
}

func TestProbeConfigResolution(t *testing.T) {
	legacy := &HealthPingConfig{Destination: "https://example.invalid/legacy", HttpMethod: " GET "}
	for _, tc := range []struct {
		name   string
		config *Config
		groups int
		method string
	}{
		{"disabled", &Config{PingConfig: legacy}, 0, ""},
		{"legacy-nil-policy", &Config{SubjectSelector: []string{"exit-"}}, 1, "GET"},
		{"legacy-empty-policy", &Config{SubjectSelector: []string{"exit-"}, PingConfig: &HealthPingConfig{}}, 1, "HEAD"},
		{"legacy-policy", &Config{SubjectSelector: []string{"exit-"}, PingConfig: legacy}, 1, "GET"},
		{"multi-wins", &Config{SubjectSelector: []string{"ignored-"}, PingConfig: legacy, PingGroups: []*HealthPingGroup{
			{SubjectSelector: []string{"exit-", "exit-special"}, PingConfig: &HealthPingConfig{HttpMethod: "  "}},
			{SubjectSelector: []string{"other-"}},
		}}, 2, "GET"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := &Observer{hpm: NewManager(context.Background(), nil, resolvePingGroups(tc.config)), ohm: configTestSelector{tags: []string{"other-a", "exit-special", "exit-normal", "ignored-a"}}}
			value, err := o.ProbeConfig(context.Background())
			if err != nil || !value.GetAvailable() || value.Kind != "burst" || value.UnavailableReason != "" || value.Generation != nil || len(value.Groups) != tc.groups {
				t.Fatalf("configuration = %v, error = %v", value, err)
			}
			if tc.groups == 0 {
				return
			}
			group := value.Groups[0]
			if !group.SubjectsAvailable || !slices.Equal(group.Subjects, []string{"exit-normal", "exit-special"}) || group.HttpMethod != tc.method {
				t.Fatalf("resolution = %v", group)
			}
			if tc.groups == 2 {
				if value.Groups[1].GroupIndex != 1 || !slices.Equal(value.Groups[1].Subjects, []string{"other-a"}) || group.Destination == legacy.Destination {
					t.Fatalf("multi-group precedence/order = %v", value)
				}
			}
		})
	}
}

func TestProbeConfigPolicyMatchesScheduler(t *testing.T) {
	groups := []*HealthPingGroup{{SubjectSelector: []string{"exit-"}, PingConfig: &HealthPingConfig{
		Destination: " https://example.invalid/base ", Connectivity: " https://example.invalid/net?token=credential ",
		Interval: 9, Timeout: int64(1500 * time.Microsecond), SamplingCount: 4, HttpMethod: " POST ",
		ProbeOutboundTag: " transport ", FailureThreshold: 3,
		Retry: &ProbeRetryConfig{InitialBackoff: int64(1250 * time.Microsecond), MaxBackoff: int64(2500 * time.Microsecond)},
		DestinationsByPrefix: map[string]string{
			"": "https://example.invalid/all", "exit-": " https://example.invalid/short ",
			"exit-special": "https://example.invalid/long", "exit-special-empty": "  ",
		},
	}}}
	o := &Observer{hpm: NewManager(context.Background(), nil, groups), ohm: configTestSelector{tags: []string{"exit-special-empty", "exit-normal"}}}
	hp := o.hpm.Groups()[0]
	value, err := o.ProbeConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	g := value.Groups[0]
	if g.IntervalMs != float64(hp.Settings.Interval)/float64(time.Millisecond) || g.IntervalMs != 10000 || g.TimeoutMs != 1.5 || g.Retry.InitialBackoffMs != 1.25 || g.Retry.MaxBackoffMs != 2.5 || g.Retry.MaxRetries != 0 || g.SamplingCount != 4 || g.FailureThreshold != 3 || g.KeepAlive || g.Http2 || g.HttpMethod != "POST" {
		t.Fatalf("normalized policy = %v", g)
	}
	for _, tag := range g.Subjects {
		client, transport, destination := hp.pingClientFor(context.Background(), tag)
		client.CloseIdleConnections()
		if transport != g.ProbeOutboundTag || g.EffectiveDestinations[tag] != observatory.DisplayProbeURL(destination) || client.destination != destination {
			t.Fatalf("scheduler and snapshot disagree for %q", tag)
		}
	}
	if g.EffectiveDestinations["exit-special-empty"] != "https://example.invalid/long" || g.EffectiveDestinations["exit-normal"] != "https://example.invalid/short" || g.DestinationsByPrefix["exit-special-empty"] != "" || strings.Contains(g.Connectivity, "credential") {
		t.Fatalf("override/sanitization = %v", g)
	}
	// Mutate every returned mutable policy container, not only selectors.
	g.Subjects[0], g.Selectors[0], g.DestinationsByPrefix["exit-"], g.EffectiveDestinations["exit-normal"] = "changed", "changed", "changed", "changed"
	g.Retry.InitialBackoffMs = -1
	second, err := o.ProbeConfig(context.Background())
	if err != nil || second.Groups[0].Retry.InitialBackoffMs != 1.25 || second.Groups[0].Subjects[0] == "changed" || second.Groups[0].Selectors[0] == "changed" || second.Groups[0].EffectiveDestinations["exit-normal"] == "changed" || second.Groups[0].DestinationsByPrefix["exit-"] == "changed" {
		t.Fatalf("snapshot alias = %v, error = %v", second, err)
	}
}

func TestProbeConfigAvailabilityAndReadOnly(t *testing.T) {
	ctx := context.Background()
	value, err := (&Observer{}).ProbeConfig(ctx)
	if err != nil || value.Available || value.UnavailableReason != "not_initialized" {
		t.Fatalf("uninitialized = %v, error = %v", value, err)
	}
	o := &Observer{hpm: NewManager(ctx, nil, []*HealthPingGroup{{SubjectSelector: []string{"exit-"}}})}
	value, err = o.ProbeConfig(ctx)
	if err != nil || value.Groups[0].SubjectsAvailable {
		t.Fatalf("unresolvable membership = %v, error = %v", value, err)
	}
	o.ohm = configTestSelector{}
	value, err = o.ProbeConfig(ctx)
	if err != nil || !value.Groups[0].SubjectsAvailable || len(value.Groups[0].Subjects) != 0 {
		t.Fatalf("empty membership = %v, error = %v", value, err)
	}
	hp := o.hpm.Groups()[0]
	hp.PutResult("exit-a", 5*time.Millisecond)
	hp.access.Lock()
	before := *hp.Results["exit-a"]
	samples := make([]pingRTT, len(before.rtts))
	for index, sample := range before.rtts {
		samples[index] = *sample
	}
	hp.access.Unlock()
	changes := 0
	cancel := o.OnChange(func() { changes++ })
	defer cancel()
	for range 20 {
		if _, err := o.ProbeConfig(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if changes != 0 || !reflect.DeepEqual(before, *hp.Results["exit-a"]) || hp.ticker != nil {
		t.Fatal("config read touched samples, caches, notifications or scheduling")
	}
	for index, sample := range hp.Results["exit-a"].rtts {
		if samples[index] != *sample {
			t.Fatal("config read changed a sample")
		}
	}
	// The same normalized retry validator returns bounded, URL-free errors.
	hp.Settings.Retry.MaxRetries = 4
	if _, err := o.ProbeConfig(ctx); err == nil || strings.Contains(err.Error(), "http") {
		t.Fatalf("invalid retry = %v", err)
	}
}

func TestProbeConfigDoesNotWaitForInflightProbe(t *testing.T) {
	contractLoopbackDialer(t)
	entered, release := make(chan struct{}), make(chan struct{})
	var first sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first.Do(func() { close(entered) })
		select {
		case <-release:
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)
	ctx := context.Background()
	o := &Observer{hpm: NewManager(ctx, nil, []*HealthPingGroup{{SubjectSelector: []string{"probe-"}, PingConfig: &HealthPingConfig{Destination: server.URL, Timeout: int64(time.Minute), Interval: int64(time.Hour)}}}), ohm: configTestSelector{tags: []string{"probe-a"}}}
	if err := o.Start(); err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	contractWait(t, entered, "scheduled HTTP probe")
	hp := o.hpm.Groups()[0]
	// Readers must not need the sample/publication lock, even during a live request.
	hp.access.Lock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			value, err := o.ProbeConfig(ctx)
			if err != nil || !value.Available || len(value.Groups) != 1 {
				t.Errorf("snapshot while probing = %v, %v", value, err)
			}
		}
	}()
	select {
	case <-done:
		hp.access.Unlock()
	case <-time.After(2 * time.Second):
		hp.access.Unlock()
		contractWait(t, done, "reader cleanup")
		t.Fatal("snapshot waited for sample/publication lock")
	}
	hp.access.Lock()
	if len(hp.Results) != 0 {
		t.Error("read published a sample while HTTP probe was still blocked")
	}
	hp.access.Unlock()
}

func TestProbeConfigConcurrentMeasurementsAndTrack(t *testing.T) {
	ctx := context.Background()
	o := &Observer{hpm: NewManager(ctx, nil, []*HealthPingGroup{{SubjectSelector: []string{"probe-"}}}), ohm: configTestSelector{tags: []string{"probe-a", "follower-a"}}, track: newTrackIndex([]*TrackGroup{{Probe: "probe-a", Outbounds: []string{"follower-a"}}})}
	hp := o.hpm.Groups()[0]
	hp.PutResult("probe-a", time.Millisecond)
	before, err := o.ProbeConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			hp.PutResult("probe-a", time.Millisecond)
			hp.Cleanup([]string{"probe-a"})
		}
	})
	wg.Go(func() {
		for range 100 {
			if _, err := o.SetForceDown([]ForceDown{{Tag: "probe-a", Reason: "test"}}); err != nil {
				t.Error(err)
			}
			if _, err := o.SetForceDown(nil); err != nil {
				t.Error(err)
			}
		}
	})
	for range 4 {
		wg.Go(func() {
			for range 100 {
				value, err := o.ProbeConfig(ctx)
				if err != nil || !proto.Equal(value, before) {
					t.Errorf("policy changed with measurements/force down: %v, %v", value, err)
				}
				if _, err := o.GetTrack(ctx); err != nil {
					t.Error(err)
				}
				if _, err := o.GetObservation(ctx); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if got := before.Groups[0].Subjects; !slices.Equal(got, []string{"probe-a"}) {
		t.Fatalf("track follower reported as independent probe: %v", got)
	}
	if got := o.MeasuredObservation(); len(got) != 1 || !got[0].Alive || got[0].HealthPing.All != 10 {
		t.Fatalf("measurement window changed: %v", got)
	}
}

func TestProbeConfigConcurrentAndCancelled(t *testing.T) {
	o := &Observer{hpm: NewManager(context.Background(), nil, []*HealthPingGroup{{SubjectSelector: []string{"exit-"}}})}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				value, err := o.ProbeConfig(context.Background())
				if err != nil || len(value.Groups) != 1 || value.Groups[0].HttpMethod != "GET" {
					t.Errorf("%v %v", value, err)
				}
			}
		})
	}
	wg.Wait()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := o.ProbeConfig(ctx); err == nil {
		t.Fatal("cancelled snapshot accepted")
	}
}
