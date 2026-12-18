// Package hostready reports what about the host limits Stem's latency, as
// sentences an operator can act on (ADR-0014 §1 and §5). It reads; it never
// changes the host. The host's power profile and a container's limits are the
// host's to set, so no command is shown (§29/§36).
package hostready

import (
	"fmt"
	"maps"
	"slices"
)

// ItemID names one readiness finding.
type ItemID string

// The closed set of findings.
const (
	// PowerSaving: CPU idle states add their exit latency to a reply that
	// arrives while the core sleeps.
	PowerSaving ItemID = "power_saving"
	// RealtimePriorityRefused: the reflector cannot run at real-time
	// priority, so replies wait behind other work on a busy CPU.
	RealtimePriorityRefused ItemID = "realtime_refused"
	// MemlockLow: XDP's receive buffers do not fit the memory-lock limit.
	MemlockLow ItemID = "memlock_low"
	// UnprivilegedContainer: XDP cannot load in this container.
	UnprivilegedContainer ItemID = "unprivileged_container"
	// InterruptCoalescing: the NIC holds frames before interrupting.
	InterruptCoalescing ItemID = "interrupt_coalescing"
)

// The reflector's workers run SCHED_FIFO at this priority (src/reflector).
const workerRealtimePriority = 10

// One queue's UMEM: 4,096 frames of 4 KiB (ADR-0014 §2).
const umemBytesPerQueue = 16 << 20

// Exit latencies at or below this cost a reply less than the rest of the path.
const powerSavingThresholdUs = 20

// Interrupt coalescing at or below this is within a reply's own jitter.
const coalescingThresholdUs = 50

// Item is one finding.
type Item struct {
	ID ItemID `json:"id" jsonschema:"enum=power_saving,enum=realtime_refused,enum=memlock_low,enum=unprivileged_container,enum=interrupt_coalescing"`
	// Interface is set for a per-interface finding.
	Interface string `json:"interface,omitempty"`
	// Microseconds is the delay the finding adds, where it is known.
	Microseconds int    `json:"microseconds,omitempty"`
	Detail       string `json:"detail"`
}

// Report lists the findings; none means nothing on the host limits latency.
type Report struct {
	Items []Item `json:"items"`
}

// Host is what the probe read. A zero field was not readable.
type Host struct {
	// Governor is the cpufreq scaling governor, "" when there is none.
	Governor string
	// DeepestIdleExitUs is the exit latency of the deepest enabled CPU idle
	// state, 0 when unknown.
	DeepestIdleExitUs int
	InitialUserNS     bool
	// RTPrio and Memlock are the soft limits this process runs with.
	RTPrio  uint64
	Memlock uint64
	// MemlockUnlimited is set when RLIMIT_MEMLOCK is RLIM_INFINITY.
	MemlockUnlimited bool
	// SysNice and IPCLock are the effective CAP_SYS_NICE and CAP_IPC_LOCK,
	// which lift the real-time priority and memory-lock limits as the
	// kernel's own checks do.
	SysNice bool
	IPCLock bool
	// CoalesceRxUs is each interface's rx-usecs.
	CoalesceRxUs map[string]int
	// Linux is false where none of this applies.
	Linux bool
}

// Evaluate turns what the probe read into findings.
func Evaluate(h Host) Report {
	items := []Item{}
	if !h.Linux {
		return Report{Items: items}
	}
	if h.DeepestIdleExitUs > powerSavingThresholdUs ||
		(h.DeepestIdleExitUs == 0 && h.Governor != "" && h.Governor != "performance") {
		items = append(items, Item{
			ID:           PowerSaving,
			Microseconds: h.DeepestIdleExitUs,
			Detail:       powerSavingDetail(h.DeepestIdleExitUs),
		})
	}
	if !h.InitialUserNS {
		items = append(items, Item{
			ID: UnprivilegedContainer,
			Detail: "Stem runs in an unprivileged container, which cannot use XDP. " +
				"Run it in a VM or on the host for full speed.",
		})
	}
	if !h.SysNice && h.RTPrio < workerRealtimePriority {
		items = append(items, Item{ID: RealtimePriorityRefused, Detail: realtimeDetail(h.InitialUserNS)})
	}
	if !h.IPCLock && !h.MemlockUnlimited && h.Memlock < umemBytesPerQueue {
		items = append(items, Item{ID: MemlockLow, Detail: memlockDetail(h.InitialUserNS)})
	}
	for _, name := range slices.Sorted(maps.Keys(h.CoalesceRxUs)) {
		us := h.CoalesceRxUs[name]
		if us > coalescingThresholdUs {
			items = append(items, Item{
				ID:           InterruptCoalescing,
				Interface:    name,
				Microseconds: us,
				Detail: fmt.Sprintf("%s holds received frames for up to %d µs before it interrupts "+
					"the CPU, which adds to every reply. For latency tests, lower its interrupt "+
					"coalescing in the host's network settings.", name, us),
			})
		}
	}
	return Report{Items: items}
}

func powerSavingDetail(us int) string {
	if us == 0 {
		return "This host's CPU power saving adds to every reply. " +
			"For latency tests, set the host to its performance profile."
	}
	return fmt.Sprintf("This host's CPU power saving adds about %d µs to every reply. "+
		"For latency tests, set the host to its performance profile.", us)
}

func realtimeDetail(initialUserNS bool) string {
	if initialUserNS {
		return "The service may not run at real-time priority, so replies can wait behind other " +
			"work on a busy CPU. Reinstall Stem to restore it."
	}
	return "This container may not run at real-time priority, so replies can wait behind other " +
		"work on a busy CPU. The container's host must raise its real-time priority limit."
}

func memlockDetail(initialUserNS bool) string {
	if initialUserNS {
		return "The memory-lock limit is too low for XDP's receive buffers. Reinstall Stem to restore it."
	}
	return "The memory-lock limit is too low for XDP's receive buffers. " +
		"The container's host must raise its memory-lock limit."
}
