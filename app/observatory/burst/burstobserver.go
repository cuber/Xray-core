package burst

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/xtls/xray-core/app/observatory"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/signal"
	"github.com/xtls/xray-core/common/signal/done"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/extension"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/proxy"
	"google.golang.org/protobuf/proto"
)

type Observer struct {
	config *Config
	ctx    context.Context

	statusLock sync.Mutex
	hpm        *Manager

	finished *done.Instance

	ohm outbound.Manager

	track trackIndex
	force forceDownState

	// changes notifies a change of GetObservation (Core spec027 TL-5); relayCancel ends the relay
	// subscription that feeds it.
	changes     signal.Broadcast
	relayCancel func()
}

// OnChange implements extension.ChangeNotifier (Core spec027 TL-5).
func (o *Observer) OnChange(fn func()) (cancel func()) {
	return o.changes.Subscribe(fn)
}

// subscribeRelays forwards relay changes: a relay refusal changes the observation without a probe
// result (Core spec027 D12).
func (o *Observer) subscribeRelays() {
	o.relayCancel = extension.OnRelayChange(o.changes.Fire)
}

// GetObservation is the selection view that balancers read: a forced probe
// (spec015) and its tracked copies are dead.
func (o *Observer) GetObservation(ctx context.Context) (proto.Message, error) {
	return &observatory.ObservationResult{Status: o.createResult()}, nil
}

// MeasuredObservation is the control-plane view: the probes' measurements, with
// the force fields set on forced probes (spec015 F8), and no tracked copies.
func (o *Observer) MeasuredObservation() []*observatory.OutboundStatus {
	return o.force.load().apply(o.probeResult(), false)
}

// GetTrack reports the track groups as loaded, each with its probe's current
// measured status (spec014), force fields included (spec015).
func (o *Observer) GetTrack(ctx context.Context) ([]*observatory.TrackStatus, error) {
	statuses := o.track.statuses(o.MeasuredObservation())
	for _, s := range statuses {
		for _, tag := range s.Outbounds {
			if reason := o.relayRefusal(tag); reason != "" {
				if s.Refused == nil {
					s.Refused = make(map[string]string)
				}
				s.Refused[tag] = reason
			}
		}
	}
	return statuses, nil
}

// relayStatusReporter is a Hy2 relay outbound (Core spec024 R6), seen without importing Hy2.
type relayStatusReporter interface {
	RelayStatus() (status, user string, ok bool)
}

// relayRefusal is why a tracked outbound is dead on its own, or empty: a relay outbound the server refused
// or cannot relay for. no_connection and bound follow the probe.
func (o *Observer) relayRefusal(tag string) string {
	if o.ohm == nil {
		return ""
	}
	handler, ok := o.ohm.GetHandler(tag).(interface{ GetOutbound() proxy.Outbound })
	if !ok {
		return ""
	}
	reporter, ok := handler.GetOutbound().(relayStatusReporter)
	if !ok {
		return ""
	}
	switch status, _, relay := reporter.RelayStatus(); {
	case !relay:
		return ""
	case status == "unknown" || status == "denied" || status == "unsupported":
		return "hysteria relay " + status
	}
	return ""
}

// Observes implements extension.ObservedOutbounds (Core spec019 M6): a subject selector of the
// observatory or of a ping group matches it as a prefix, or it follows a probe (track, spec014).
func (o *Observer) Observes(tag string) bool {
	if _, follows := o.track.probeOf[tag]; follows {
		return true
	}
	if o.config == nil {
		return false
	}
	selectors := slices.Clone(o.config.SubjectSelector)
	for _, group := range o.config.PingGroups {
		selectors = append(selectors, group.SubjectSelector...)
	}
	for _, selector := range selectors {
		if strings.HasPrefix(tag, selector) {
			return true
		}
	}
	return false
}

func (o *Observer) Check(tag []string) {
	_ = o.hpm.Check(o.track.probes(tag))
}

// createResult is the probed statuses, forced ones dead, followed by the tracked
// copies, which inherit that.
func (o *Observer) createResult() []*observatory.OutboundStatus {
	result := o.force.load().apply(o.probeResult(), true)
	tracked := o.track.follow(result)
	for _, s := range tracked {
		if reason := o.relayRefusal(s.OutboundTag); reason != "" {
			s.Alive = false
			s.LastErrorReason = reason
		}
	}
	return append(result, tracked...)
}

func (o *Observer) probeResult() []*observatory.OutboundStatus {
	var result []*observatory.OutboundStatus
	o.hpm.WalkResults(func(name string, stats HealthPingStats) {
		status := observatory.OutboundStatus{
			Alive:           stats.Alive,
			Delay:           stats.Average.Milliseconds(),
			LastErrorReason: "",
			OutboundTag:     name,
			LastSeenTime:    0,
			LastTryTime:     0,
			HealthPing: &observatory.HealthPingMeasurementResult{
				All:       int64(stats.All),
				Fail:      int64(stats.Fail),
				Deviation: int64(stats.Deviation),
				Average:   int64(stats.Average),
				Max:       int64(stats.Max),
				Min:       int64(stats.Min),
				FailurePolicy: &observatory.ProbeFailurePolicy{
					Threshold:           int32(stats.FailureThreshold),
					ConsecutiveFailures: int32(stats.ConsecutiveFailures),
					Pending:             stats.Alive && stats.ConsecutiveFailures > 0,
				},
			},
		}
		result = append(result, &status)
	})
	return result
}

func (o *Observer) Type() interface{} {
	return extension.ObservatoryType()
}

func (o *Observer) Start() error {
	if len(o.hpm.Groups()) == 0 {
		return nil
	}
	o.subscribeRelays()
	o.finished = done.New()
	o.hpm.StartAll(func(selector []string) ([]string, error) {
		hs, ok := o.ohm.(outbound.HandlerSelector)
		if !ok {
			return nil, errors.New("outbound.Manager is not a HandlerSelector")
		}
		return hs.Select(selector), nil
	})
	return nil
}

func (o *Observer) Close() error {
	if o.relayCancel != nil {
		o.relayCancel()
	}
	if o.finished != nil {
		o.hpm.StopAll()
		return o.finished.Close()
	}
	return nil
}

// resolvePingGroups returns the effective HealthPingGroup list: new-style
// `ping_groups` wins; otherwise fall back to legacy `subject_selector` +
// `ping_config` as a single group.
//
// Legacy no-op behavior: if the legacy config has an empty subject_selector
// (historically used to disable burst probing without removing the block),
// we return nil so Start() skips scheduler setup and nothing is probed,
// matching the pre-multi-group behavior. This avoids rejecting existing
// deployments at load time.
func resolvePingGroups(config *Config) []*HealthPingGroup {
	if len(config.GetPingGroups()) > 0 {
		return config.GetPingGroups()
	}
	if len(config.GetSubjectSelector()) == 0 {
		return nil
	}
	return []*HealthPingGroup{{
		SubjectSelector: config.GetSubjectSelector(),
		PingConfig:      config.GetPingConfig(),
	}}
}

func New(ctx context.Context, config *Config) (*Observer, error) {
	var outboundManager outbound.Manager
	var dispatcher routing.Dispatcher
	err := core.RequireFeatures(ctx, func(om outbound.Manager, rd routing.Dispatcher) {
		outboundManager = om
		dispatcher = rd
	})
	if err != nil {
		return nil, errors.New("Cannot get depended features").Base(err)
	}
	groups := resolvePingGroups(config)
	if err := ValidatePingGroups(groups); err != nil {
		return nil, err
	}
	if err := ValidateTrackShape(config.GetTrack()); err != nil {
		return nil, err
	}
	o := &Observer{
		config: config,
		ctx:    ctx,
		ohm:    outboundManager,
		hpm:    NewManager(ctx, dispatcher, groups),
		track:  newTrackIndex(config.GetTrack()),
	}
	o.hpm.SetOnChange(o.changes.Fire)
	return o, nil
}

func init() {
	common.Must(common.RegisterConfig((*Config)(nil), func(ctx context.Context, config interface{}) (interface{}, error) {
		return New(ctx, config.(*Config))
	}))
}
