package inbound

import (
	"context"
	"sync"

	"github.com/xtls/xray-core/app/proxyman"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/mux"
	"github.com/xtls/xray-core/common/mux/singmux"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/policy"
	"github.com/xtls/xray-core/features/stats"
	"github.com/xtls/xray-core/proxy"
	"github.com/xtls/xray-core/transport/internet"
	"google.golang.org/protobuf/proto"
)

func getStatCounter(v *core.Instance, tag string) (stats.Counter, stats.Counter) {
	var uplinkCounter stats.Counter
	var downlinkCounter stats.Counter

	policy := v.GetFeature(policy.ManagerType()).(policy.Manager)
	if len(tag) > 0 && policy.ForSystem().Stats.InboundUplink {
		statsManager := v.GetFeature(stats.ManagerType()).(stats.Manager)
		name := "inbound>>>" + tag + ">>>traffic>>>uplink"
		c, _ := statsManager.GetOrRegisterCounter(name)
		if c != nil {
			uplinkCounter = c
		}
	}
	if len(tag) > 0 && policy.ForSystem().Stats.InboundDownlink {
		statsManager := v.GetFeature(stats.ManagerType()).(stats.Manager)
		name := "inbound>>>" + tag + ">>>traffic>>>downlink"
		c, _ := statsManager.GetOrRegisterCounter(name)
		if c != nil {
			downlinkCounter = c
		}
	}

	return uplinkCounter, downlinkCounter
}

type AlwaysOnInboundHandler struct {
	instanceID     string
	epoch          *session.LifecycleEpoch
	proxyConfig    interface{}
	receiverConfig *proxyman.ReceiverConfig
	proxy          proxy.Inbound
	workers        []worker
	mux            *mux.Server
	stream         *internet.MemoryStreamConfig
	tag            string
	closeOnce      sync.Once
	closeErr       error
}

func NewAlwaysOnInboundHandler(ctx context.Context, tag string, receiverConfig *proxyman.ReceiverConfig, proxyConfig interface{}) (*AlwaysOnInboundHandler, error) {
	epoch := new(session.LifecycleEpoch)
	address := receiverConfig.Listen.AsAddress()
	if address == nil {
		address = net.AnyIP
	}
	addresses := []net.Address{address}
	if len(receiverConfig.ListenAddresses) > 0 {
		if receiverConfig.Listen != nil || receiverConfig.PortList == nil {
			return nil, errors.New("listen_addresses requires ports and no single listen address")
		}
		addresses = nil
		seen := make(map[string]bool)
		for _, entry := range receiverConfig.ListenAddresses {
			a := entry.AsAddress()
			if a == nil || !a.Family().IsIP() || a.IP().IsUnspecified() || seen[a.String()] {
				return nil, errors.New("listen_addresses requires unique explicit IP addresses")
			}
			seen[a.String()] = true
			addresses = append(addresses, a)
		}
	}
	sniffingRequest, err := proxyman.BuildSniffingRequest(receiverConfig.SniffingSettings)
	if err != nil {
		return nil, err
	}
	src := net.TCPDestination(net.AnyIP, 0)
	if receiverConfig.Listen != nil {
		src.Address = receiverConfig.Listen.AsAddress()
	}
	if receiverConfig.PortList != nil && len(receiverConfig.PortList.Range) > 0 {
		src.Port = net.Port(receiverConfig.PortList.Range[0].From)
	}
	mss, err := internet.ToMemoryStreamConfig(receiverConfig.StreamSettings)
	if err != nil {
		return nil, errors.New("failed to parse stream config").Base(err)
	}
	if mss.QuicStats != nil {
		mss.QuicStats.LifecycleEpoch = epoch
	}

	instanceID := session.NewLifecycleID()
	newCtx := session.ContextWithInbound(ctx, &session.Inbound{Tag: tag, OriginTag: tag, InstanceID: instanceID, Source: src, LifecycleEpoch: epoch})
	newCtx = session.ContextWithContent(newCtx, &session.Content{SniffingRequest: sniffingRequest})
	newCtx = session.ContextWithStreamSettings(newCtx, mss)

	rawProxy, err := common.CreateObject(newCtx, proxyConfig)
	if err != nil {
		return nil, err
	}
	p, ok := rawProxy.(proxy.Inbound)
	if !ok {
		return nil, errors.New("not an inbound proxy.")
	}

	h := &AlwaysOnInboundHandler{
		instanceID:     instanceID,
		epoch:          epoch,
		receiverConfig: receiverConfig,
		proxyConfig:    proxyConfig,
		proxy:          p,
		mux:            mux.NewServerWithSingMux(ctx, singMuxOptions(receiverConfig.SingMux, p)),
		stream:         mss,
		tag:            tag,
	}

	uplinkCounter, downlinkCounter := getStatCounter(core.MustFromContext(ctx), tag)

	nl := p.Network()
	pl := receiverConfig.PortList

	if receiverConfig.ReceiveOriginalDestination {
		if mss.SocketSettings == nil {
			mss.SocketSettings = &internet.SocketConfig{}
		}
		if mss.SocketSettings.Tproxy == internet.SocketConfig_Off {
			mss.SocketSettings.Tproxy = internet.SocketConfig_Redirect
		}
		mss.SocketSettings.ReceiveOriginalDestAddress = true
	}
	if pl == nil {
		if net.HasNetwork(nl, net.Network_UNIX) {
			errors.LogDebug(ctx, "creating unix domain socket worker on ", address)

			worker := &dsWorker{
				instanceID:      instanceID,
				ownership:       streamOwnership{epoch: epoch},
				address:         address,
				proxy:           p,
				stream:          mss,
				tag:             tag,
				dispatcher:      h.mux,
				sniffingRequest: sniffingRequest,
				uplinkCounter:   uplinkCounter,
				downlinkCounter: downlinkCounter,
				ctx:             ctx,
			}
			h.workers = append(h.workers, worker)
		}
	}
	if pl != nil {
		for _, address := range addresses {
			for _, pr := range pl.Range {
				for port := pr.From; port <= pr.To; port++ {
					if net.HasNetwork(nl, net.Network_TCP) {
						errors.LogDebug(ctx, "creating stream worker on ", address, ":", port)

						worker := &tcpWorker{
							instanceID:      instanceID,
							ownership:       streamOwnership{epoch: epoch},
							address:         address,
							port:            net.Port(port),
							proxy:           p,
							stream:          mss,
							recvOrigDest:    receiverConfig.ReceiveOriginalDestination,
							tag:             tag,
							dispatcher:      h.mux,
							sniffingRequest: sniffingRequest,
							uplinkCounter:   uplinkCounter,
							downlinkCounter: downlinkCounter,
							ctx:             ctx,
						}
						h.workers = append(h.workers, worker)
					}

					if net.HasNetwork(nl, net.Network_UDP) {
						worker := &udpWorker{
							instanceID:      instanceID,
							tag:             tag,
							proxy:           p,
							address:         address,
							port:            net.Port(port),
							dispatcher:      h.mux,
							sniffingRequest: sniffingRequest,
							uplinkCounter:   uplinkCounter,
							downlinkCounter: downlinkCounter,
							stream:          mss,
							ctx:             ctx,
						}
						h.workers = append(h.workers, worker)
					}
				}
			}
		}
	}

	return h, nil
}

// Start implements common.Runnable.
func (h *AlwaysOnInboundHandler) Start() error {
	// for inbound without worker (TUN)
	if run, ok := h.proxy.(common.Runnable); ok {
		if err := run.Start(); err != nil {
			return errors.New("failed to start proxy").Base(err)
		}
	}
	for _, worker := range h.workers {
		if err := worker.Start(); err != nil {
			// The handler owns the shared proxy, including partial-start rollback.
			_ = h.Close()
			return err
		}
	}
	return nil
}

// Close implements common.Closable.
func (h *AlwaysOnInboundHandler) Close() error {
	h.closeOnce.Do(func() {
		var errs []error
		// Stop admission and accepted I/O on every worker before closing their
		// shared protocol. Some Process implementations need protocol Close to exit.
		for _, worker := range h.workers {
			if stream, ok := worker.(interface{ stop() error }); ok {
				errs = append(errs, stream.stop())
			} else {
				errs = append(errs, worker.Close())
			}
		}
		errs = append(errs, common.Close(h.proxy))
		for _, close := range mux.StopXUDP(h.epoch) {
			close()
		}
		if h.mux != nil {
			errs = append(errs, h.mux.Close())
		}
		for _, worker := range h.workers {
			if stream, ok := worker.(interface{ wait() }); ok {
				stream.wait()
			}
		}
		if err := errors.Combine(errs...); err != nil {
			h.closeErr = errors.New("failed to close all resources").Base(err)
		}
	})
	return h.closeErr
}

func (h *AlwaysOnInboundHandler) Tag() string {
	return h.tag
}

// StreamSettings returns the stream settings the inbound's listeners are built from.
func (h *AlwaysOnInboundHandler) StreamSettings() *internet.MemoryStreamConfig {
	return h.stream
}

// MuxStats reports the inbound's sing-mux and Mux.Cool runtime state.
func (h *AlwaysOnInboundHandler) MuxStats() mux.Stats {
	return h.mux.Stats()
}

// singMuxOptions enables sing-mux as configured. Streams of a user removed from
// a user-managed inbound are refused, while its open streams continue.
func singMuxOptions(config *proxyman.SingMuxConfig, p proxy.Inbound) singmux.Options {
	if config == nil || !config.Enabled {
		return singmux.Options{}
	}
	options := singmux.Options{Enabled: true, MaxStreams: config.MaxStreams}
	if um, ok := p.(proxy.UserManager); ok {
		options.UserActive = func(ctx context.Context, email string) bool {
			return um.GetUser(ctx, email) != nil
		}
	}
	return options
}

func (h *AlwaysOnInboundHandler) GetInbound() proxy.Inbound {
	return h.proxy
}

// ReceiverSettings implements inbound.Handler.
func (h *AlwaysOnInboundHandler) ReceiverSettings() *serial.TypedMessage {
	return serial.ToTypedMessage(h.receiverConfig)
}

// ProxySettings implements inbound.Handler.
func (h *AlwaysOnInboundHandler) ProxySettings() *serial.TypedMessage {
	if v, ok := h.proxyConfig.(proto.Message); ok {
		return serial.ToTypedMessage(v)
	}
	return nil
}
