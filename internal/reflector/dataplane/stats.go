// SPDX-License-Identifier: BUSL-1.1

package dataplane

// Stats holds reflector packet statistics.
type Stats struct {
	PacketsReceived  uint64  // Number of packets received.
	PacketsReflected uint64  // Number of packets reflected.
	PacketsDropped   uint64  // Packets the kernel dropped before the reflector read them.
	BytesReceived    uint64  // Number of bytes received.
	BytesReflected   uint64  // Number of bytes reflected.
	TxErrors         uint64  // Number of transmit errors.
	RxInvalid        uint64  // Number of invalid packets received.
	SigProbeOT       uint64  // Count of PROBEOT signatures.
	SigDataOT        uint64  // Count of DATA:OT signatures.
	SigLatency       uint64  // Count of LATENCY signatures.
	SigRFC2544       uint64  // Count of RFC2544 signatures.
	SigY1564         uint64  // Count of Y.1564 signatures.
	SigMSN           uint64  // Count of the other Stem test signatures.
	BroadcastAnswers uint64  // Answers to a paired session's broadcast frames.
	BroadcastBytes   uint64  // Their bytes.
	LatencyMin       float64 // Minimum latency in microseconds.
	LatencyAvg       float64 // Average latency in microseconds.
	LatencyMax       float64 // Maximum latency in microseconds.
	LatencyCount     uint64  // Number of latency samples.
	// InterfaceReopens counts how often the interface was re-created under
	// the run and the reflector reopened on the new one.
	InterfaceReopens uint64
}

// add folds the statistics of a later session of the same run into s, so a
// reopen does not reset what an operator has been watching.
func (s Stats) add(next Stats) Stats {
	samples := s.LatencyCount + next.LatencyCount
	switch {
	case s.LatencyCount == 0:
		s.LatencyMin, s.LatencyAvg, s.LatencyMax = next.LatencyMin, next.LatencyAvg, next.LatencyMax
	case next.LatencyCount > 0:
		s.LatencyMin = min(s.LatencyMin, next.LatencyMin)
		s.LatencyMax = max(s.LatencyMax, next.LatencyMax)
		s.LatencyAvg = (s.LatencyAvg*float64(s.LatencyCount) + next.LatencyAvg*float64(next.LatencyCount)) /
			float64(samples)
	}
	s.LatencyCount = samples

	s.PacketsReceived += next.PacketsReceived
	s.PacketsReflected += next.PacketsReflected
	s.PacketsDropped += next.PacketsDropped
	s.BytesReceived += next.BytesReceived
	s.BytesReflected += next.BytesReflected
	s.TxErrors += next.TxErrors
	s.RxInvalid += next.RxInvalid
	s.SigProbeOT += next.SigProbeOT
	s.SigDataOT += next.SigDataOT
	s.SigLatency += next.SigLatency
	s.SigRFC2544 += next.SigRFC2544
	s.SigY1564 += next.SigY1564
	s.SigMSN += next.SigMSN
	s.BroadcastAnswers += next.BroadcastAnswers
	s.BroadcastBytes += next.BroadcastBytes
	s.InterfaceReopens += next.InterfaceReopens
	return s
}
