//go:build linux

package hostready

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
)

const cpu0 = "/sys/devices/system/cpu/cpu0"

// Check reads the host and evaluates it; interfaces are the ones Stem may
// test on, whose interrupt coalescing is read.
func Check(interfaces []string) Report {
	h := Host{
		Linux:             true,
		Governor:          readTrimmed(filepath.Join(cpu0, "cpufreq", "scaling_governor")),
		DeepestIdleExitUs: deepestIdleExitUs(filepath.Join(cpu0, "cpuidle")),
		InitialUserNS:     packetpath.InitialUserNamespace(),
		CoalesceRxUs:      map[string]int{},
	}
	var lim unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_RTPRIO, &lim) == nil {
		h.RTPrio = lim.Cur
	}
	if unix.Getrlimit(unix.RLIMIT_MEMLOCK, &lim) == nil {
		h.Memlock = lim.Cur
		h.MemlockUnlimited = lim.Cur == unix.RLIM_INFINITY
	}
	if eff, ok := effectiveCaps(); ok {
		h.SysNice = eff&(1<<unix.CAP_SYS_NICE) != 0
		h.IPCLock = eff&(1<<unix.CAP_IPC_LOCK) != 0
	}
	for _, name := range interfaces {
		if us, ok := rxCoalesceUs(name); ok {
			h.CoalesceRxUs[name] = us
		}
	}
	return Evaluate(h)
}

func readTrimmed(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// effectiveCaps is this process's effective capability set, from the
// CapEff line of /proc/self/status.
func effectiveCaps() (uint64, bool) {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, false
	}
	for line := range strings.Lines(string(data)) {
		if hex, found := strings.CutPrefix(line, "CapEff:"); found {
			eff, parseErr := strconv.ParseUint(strings.TrimSpace(hex), 16, 64)
			return eff, parseErr == nil
		}
	}
	return 0, false
}

// deepestIdleExitUs is the largest exit latency among the enabled idle
// states under dir (cpuidle's stateN/{latency,disable}), 0 when none reads.
func deepestIdleExitUs(dir string) int {
	states, err := filepath.Glob(filepath.Join(dir, "state*"))
	if err != nil {
		return 0
	}
	deepest := 0
	for _, state := range states {
		if readTrimmed(filepath.Join(state, "disable")) != "0" {
			continue
		}
		us, convErr := strconv.Atoi(readTrimmed(filepath.Join(state, "latency")))
		if convErr == nil && us > deepest {
			deepest = us
		}
	}
	return deepest
}

// ethtoolCoalesce mirrors the head of struct ethtool_coalesce; the kernel
// writes all 23 words, so the rest is reserved.
type ethtoolCoalesce struct {
	cmd          uint32
	rxCoalesceUs uint32
	_            [21]uint32
}

type ifreqData struct {
	name [unix.IFNAMSIZ]byte
	data unsafe.Pointer
	_    [24 - unsafe.Sizeof(uintptr(0))]byte
}

// rxCoalesceUs reads an interface's rx-usecs with ETHTOOL_GCOALESCE, which
// needs no privilege. Drivers without coalescing refuse it.
func rxCoalesceUs(name string) (int, bool) {
	if len(name) >= unix.IFNAMSIZ {
		return 0, false
	}
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return 0, false
	}
	defer unix.Close(fd)

	coalesce := ethtoolCoalesce{cmd: unix.ETHTOOL_GCOALESCE}
	req := ifreqData{data: unsafe.Pointer(&coalesce)}
	copy(req.name[:], name)
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.SIOCETHTOOL, uintptr(unsafe.Pointer(&req)))
	runtime.KeepAlive(&coalesce)
	if errno != 0 {
		return 0, false
	}
	return int(coalesce.rxCoalesceUs), true
}
