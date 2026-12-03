package proxyidentity

import (
	"errors"
	"sync/atomic"
)

// Action contains only compiled private crypto state, never a serializable key.
type Action struct {
	codec     *Codec
	encrypted atomic.Uint64
	emitted   atomic.Uint64
	rejected  atomic.Uint64
}

func NewAction(key []byte) (*Action, error) {
	codec, err := New(key)
	if err != nil {
		return nil, err
	}
	return &Action{codec: codec}, nil
}

func (a *Action) SealRecord(claims *Claims) ([]byte, error) {
	for {
		count := a.encrypted.Load()
		if count >= 1<<32-1 {
			a.Reject()
			return nil, errors.New("proxy identity key requires rotation")
		}
		if a.encrypted.CompareAndSwap(count, count+1) {
			break
		}
	}
	record, err := a.codec.SealRecord(claims)
	if err != nil {
		a.Reject()
	}
	return record, err
}

func (a *Action) Written() { a.emitted.Add(1) }
func (a *Action) Reject()  { a.rejected.Add(1) }

func (a *Action) Stats() (emitted, rejected uint64) {
	return a.emitted.Load(), a.rejected.Load()
}

func (a *Action) Encryptions() uint64 { return a.encrypted.Load() }
