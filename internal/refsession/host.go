// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

// Host keeps a reflector's session listener in step with its pairing: open while
// there is one, with that pairing's certificate, and closed otherwise.
type Host struct {
	config HostConfig

	mu      sync.Mutex
	pairing *pairing.Pairing
	// unreadable is that Resume found a pairing which this version cannot read.
	unreadable bool
	server     *Server
	stop       context.CancelFunc
	stopped    chan struct{}
}

// HostConfig is what a [Host] works with.
type HostConfig struct {
	ServerConfig

	Store *pairing.Store
	// Listen opens the session port.
	Listen func(ctx context.Context) (net.Listener, error)
	// Failed hears of a listener that stopped by itself.
	Failed func(error)
}

// NewHost serves nothing until [Host.Resume] or [Host.Pair].
func NewHost(config HostConfig) *Host { return &Host{config: config} }

// Resume opens the port for the pairing made before a restart. Without one it
// does nothing.
func (h *Host) Resume(ctx context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	kept, err := h.config.Store.Load()
	if errors.Is(err, pairing.ErrNotPaired) {
		return nil
	}
	if err != nil {
		h.unreadable = storedfile.Refused(err)
		return err
	}
	return h.serve(ctx, kept)
}

// Pair makes a new pairing and its code, for a test master that reaches this
// reflector at address, with sessions of at most maxMbps, or 0 for the limits the
// host has. It replaces any pairing there was: that one's session
// ends and its code stops working, even when the port cannot be opened again.
func (h *Host) Pair(ctx context.Context, address string, maxMbps float64) (pairing.Code, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	made, code, err := h.config.Store.Create(address, maxMbps)
	if err != nil {
		return pairing.Code{}, err
	}
	h.unreadable = false
	h.close()
	if err = h.serve(ctx, made); err != nil {
		return pairing.Code{}, errors.Join(err, h.config.Store.Remove())
	}
	return code, nil
}

// Unpair ends the session in progress, closes the port and removes the pairing.
func (h *Host) Unpair() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.close()
	if err := h.config.Store.Remove(); err != nil {
		return err
	}
	h.unreadable = false
	return nil
}

// Close closes the port and keeps the pairing, for a daemon that is stopping.
func (h *Host) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.server != nil {
		h.server.refuse(ReasonIdle) // Not revoked: the test master's code stays good.
	}
	h.close()
}

// Status is what an operator may see of a pairing. It has no secret in it.
type Status struct {
	Paired      bool
	Since       time.Time
	Fingerprint string
	MaxMbps     float64
	Restored    bool
	// Unreadable is a saved pairing that this version cannot read. None is in use then.
	Unreadable bool
	// Session is the one in progress, or nil.
	Session *Session
}

// Status is the pairing's state now.
func (h *Host) Status() Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pairing == nil {
		return Status{Unreadable: h.unreadable}
	}
	return Status{
		Paired: true, Since: h.pairing.Created, Fingerprint: h.pairing.Fingerprint, MaxMbps: h.pairing.MaxMbps,
		Restored: h.pairing.Restored, Session: h.server.Current(),
	}
}

func (h *Host) serve(ctx context.Context, p *pairing.Pairing) error {
	ln, err := h.config.Listen(ctx)
	if err != nil {
		return fmt.Errorf("open the session port: %w", err)
	}
	// The listener outlives the request that opened it.
	serving, stop := context.WithCancel(context.WithoutCancel(ctx))
	config := h.config.ServerConfig
	if p.MaxMbps > 0 { // 0 is no limit of the operator's
		config.Limits.RateMbps = min(config.Limits.RateMbps, p.MaxMbps)
	}
	server := NewServer(p, config)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		if serveErr := server.Serve(serving, ln); serveErr != nil {
			h.config.Failed(serveErr)
		}
	}()
	h.pairing, h.server, h.stop, h.stopped = p, server, stop, stopped
	return nil
}

func (h *Host) close() {
	if h.stop == nil {
		return
	}
	h.stop()
	<-h.stopped
	h.pairing, h.server, h.stop, h.stopped = nil, nil, nil, nil
}
