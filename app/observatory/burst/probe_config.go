package burst

import (
	"context"
	"slices"
	"time"

	"github.com/xtls/xray-core/app/observatory"
	"github.com/xtls/xray-core/features/outbound"
)

// ProbeConfig reads the normalized objects used by the active scheduler. It
// creates no client, resets no samples and never consults a configuration file.
func (o *Observer) ProbeConfig(ctx context.Context) (*observatory.ProbeRuntimeConfig, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := &observatory.ProbeRuntimeConfig{Available: true, Kind: "burst"}
	if o.hpm == nil {
		out.Available, out.UnavailableReason = false, "not_initialized"
		return out, nil
	}
	for index, hp := range o.hpm.Groups() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		settings := hp.Settings
		policy, err := settings.Retry.Normalize()
		if err != nil {
			return nil, err
		}
		group := &observatory.ProbeRuntimeGroup{
			GroupIndex: uint32(index), Selectors: slices.Clone(hp.Selector),
			ProbeOutboundTag: settings.ProbeOutboundTag,
			Destination:      observatory.DisplayProbeURL(settings.Destination), Connectivity: observatory.DisplayProbeURL(settings.Connectivity),
			HttpMethod: settings.HttpMethod, IntervalMs: float64(settings.Interval) / float64(time.Millisecond),
			TimeoutMs: float64(settings.Timeout) / float64(time.Millisecond), SamplingCount: int32(settings.SamplingCount),
			KeepAlive: settings.KeepAlive, Http2: settings.HTTP2, FailureThreshold: int32(settings.FailureThreshold),
			Retry: &observatory.ProbeRuntimeRetry{
				MaxRetries:       int32(policy.MaxRetries),
				InitialBackoffMs: float64(policy.InitialBackoff) / float64(time.Millisecond), MaxBackoffMs: float64(policy.MaxBackoff) / float64(time.Millisecond),
			},
			DestinationsByPrefix:  make(map[string]string, len(settings.DestinationsByPrefix)),
			EffectiveDestinations: make(map[string]string),
		}
		if group.HttpMethod == "" {
			group.HttpMethod = "GET" // net/http's effective method for an empty string.
		}
		for prefix, destination := range settings.DestinationsByPrefix {
			group.DestinationsByPrefix[prefix] = observatory.DisplayProbeURL(destination)
		}
		if selector, ok := o.ohm.(outbound.HandlerSelector); ok {
			group.SubjectsAvailable = true
			group.Subjects = slices.Clone(selector.Select(hp.Selector))
			slices.Sort(group.Subjects)
			for _, tag := range group.Subjects {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				group.EffectiveDestinations[tag] = observatory.DisplayProbeURL(settings.destinationFor(tag))
			}
		}
		out.Groups = append(out.Groups, group)
	}
	return out, nil
}
