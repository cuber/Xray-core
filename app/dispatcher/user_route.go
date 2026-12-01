package dispatcher

import (
	"context"

	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/protocol/userroute"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/routing"
)

// The caller's fast shape check precedes link wrapping and Stats registration.
func checkStructuredUser(raw string) error {
	if err := userroute.Validate(raw); err != nil {
		return errors.New("invalid dispatch user identity: ", err).Base(routing.ErrRouteDropped)
	}
	return nil
}

func beginUserDispatch(ctx context.Context, inbound *session.Inbound) (session.DispatchLifecycle, error) {
	if inbound != nil && inbound.DispatchLifecycle != nil {
		return beginOwnedDispatch(ctx, inbound.DispatchLifecycle)
	}
	return nil, nil
}

func beginOwnedDispatch(ctx context.Context, lifecycle session.DispatchLifecycle) (session.DispatchLifecycle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !lifecycle.BeginDispatch() {
		return nil, errors.New("connection is retiring").Base(routing.ErrRouteDropped)
	}
	return lifecycle, nil
}
