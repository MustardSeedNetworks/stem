// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	reflectorDP "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// broadcaster is the running reflector, as far as a paired session needs it.
type broadcaster interface {
	IsRunning() bool
	GetStats() reflectorDP.Stats
	AnswerBroadcasts(key [16]byte, peer net.HardwareAddr, lasts time.Duration) error
	StopBroadcasts() error
}

// pairedSessions holds the reflector to what each session asked for: its
// broadcast frames are answered while it lasts, up to the rate it agreed. The
// session server runs one session at a time.
type pairedSessions struct {
	sessionLog

	// reflector is nil while none has been started.
	reflector func() broadcaster
	// halt stops the reflector.
	halt func()
	// every is how often the bytes sent are checked.
	every time.Duration

	mu        sync.Mutex
	answering broadcaster
	last      uint64
}

func (p *pairedSessions) prepare(session *refsession.Session) (refsession.Reason, bool) {
	if session.Request.Test != refsession.TestBroadcast {
		return "", true
	}
	reflector := p.reflector()
	if reflector == nil || !reflector.IsRunning() {
		return refsession.ReasonIdle, false
	}
	last := reflector.GetStats().BroadcastBytes
	if err := reflector.AnswerBroadcasts(session.Key, session.Request.MAC, time.Until(session.Ends)); err != nil {
		logging.Error("The reflector could not answer a paired session", "event", "reflector.session.failed",
			"client_ip", session.Peer.String(), "error", err)
		return refsession.ReasonIdle, false
	}
	p.mu.Lock()
	p.answering, p.last = reflector, last
	p.mu.Unlock()
	go p.watch(session)
	return "", true
}

// watch ends a session that has been sent more than it agreed, or whose
// reflector stopped.
func (p *pairedSessions) watch(session *refsession.Session) {
	ticker := time.NewTicker(p.every)
	defer ticker.Stop()
	for {
		select {
		case <-session.Done():
			return
		case <-ticker.C:
		}
		running := p.count(session)
		if !running {
			session.End(refsession.ReasonIdle)
			return
		}
		if float64(session.Sent.Load()) > allowedBytes(session, time.Now()) {
			session.End(refsession.ReasonExceeded)
			return
		}
	}
}

// allowedBytes is what the session's rate comes to by now, and one second more:
// a rate has no meaning over an instant.
func allowedBytes(session *refsession.Session, now time.Time) float64 {
	const bytesPerMegabit = 1e6 / bitsPerByte
	return session.Request.RateMbps * bytesPerMegabit * (now.Sub(session.Started).Seconds() + 1)
}

// count adds what the reflector sent since the last look, and says whether it
// still runs.
func (p *pairedSessions) count(session *refsession.Session) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.answering == nil {
		return false
	}
	now := p.answering.GetStats().BroadcastBytes
	if now < p.last { // the operator cleared the counters
		p.last = 0
	}
	session.Sent.Add(now - p.last)
	session.Received.Add(now - p.last) // each answer is the frame it answers
	p.last = now
	return p.answering.IsRunning()
}

// SessionEnded stops the answers before the next session can start. A reflector that
// cannot be told to stop answering is stopped itself.
func (p *pairedSessions) SessionEnded(session *refsession.Session, why refsession.Reason) {
	session.Ending("ending the answers to broadcast frames")
	p.count(session)
	p.mu.Lock()
	reflector := p.answering
	p.answering = nil
	p.mu.Unlock()
	if reflector != nil {
		if err := reflector.StopBroadcasts(); err != nil && reflector.IsRunning() {
			logging.Error("The reflector was stopped: it could not end the answers to a paired session",
				"event", "reflector.session.failed", "client_ip", session.Peer.String(), "error", err)
			session.Ending("stopping the reflector")
			p.halt()
		}
	}
	p.sessionLog.SessionEnded(session, why)
}

// runningReflector is the reflector that paired sessions use.
func (s *Server) runningReflector() broadcaster {
	s.statsMu.RLock()
	defer s.statsMu.RUnlock()
	if s.reflectorExec == nil || s.reflectorExec.Dataplane() == nil {
		return nil
	}
	return s.reflectorExec.Dataplane()
}

// haltReflector stops the reflector as the operator would.
func (s *Server) haltReflector() {
	s.reflectorMu.Lock()
	defer s.reflectorMu.Unlock()
	s.statsMu.RLock()
	exec := s.reflectorExec
	s.statsMu.RUnlock()
	if exec == nil || !exec.IsRunning() {
		return
	}
	s.stopRunning(exec)
}
