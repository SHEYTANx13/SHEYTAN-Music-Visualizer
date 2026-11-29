// Package perfmon — ON-DEMAND runtime performance sampling for SHEYTAN
// Music Visualizer (run 46188188887 task: "give the app ability to read
// system info and show the performance on the system based on the user
// ask").
//
// Design contract:
//   - Sampling happens ONLY when the user asks (the facade endpoint is
//     invoked by an explicit button). There is NO background sampler,
//     NO ticker, NO automatic probing — the same user-triggered rule
//     the network probe already enforces.
//   - A CPU-percentage number is only real as a DELTA between two
//     samples of the process's own CPU time. The first sample of a
//     monitor therefore reports CPUPercent=nil with the exact reason
//     "baseline sample — sample again for a real delta"; the second
//     sample reports the measured percentage over the elapsed wall
//     time. Nothing is estimated from machine load averages or guessed.
//   - Every field names its provenance (source), so the UI can show
//     where each number came from and what is unavailable on this OS
//     with the exact reason — Unknown-with-reason, never a zero that
//     pretends to be data.
//   - Memory numbers come from runtime.MemStats (Go heap) — the
//     process's OWN footprint. Total machine memory lives in
//     internal/sysprofile (the System pane); this package does not
//     duplicate it.
//
// Platform split (perfmon_unix.go / perfmon_windows.go): process CPU
// time comes from /proc/self/stat on Linux, getrusage(2) via syscall on
// other Unix platforms, and GetProcessTimes on Windows (x/sys/windows,
// already a repository dependency). Anywhere the read fails, CPU time
// is "unavailable" with the exact reason.
package perfmon

import (
	"runtime"
	"sync"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/perf"
)

// Snapshot is one performance observation of THIS process.
type Snapshot struct {
	// CollectedAt is the sample instant (UTC).
	CollectedAt time.Time `json:"collectedAt"`
	// Uptime is the process's own age from the TRUE OS start anchor
	// (perf.ProcessStart) — never package-init time.
	UptimeSeconds float64 `json:"uptimeSeconds"`
	UptimeSource  string  `json:"uptimeSource"`
	// CPUPercent is the process CPU usage over the window since the
	// PREVIOUS sample (0..(cores)); nil on the first sample.
	CPUPercent  *float64 `json:"cpuPercent,omitempty"`
	CPUSource   string   `json:"cpuSource,omitempty"`
	CPUNote     string   `json:"cpuNote,omitempty"`
	CPUMillis   float64  `json:"cpuMillisTotal"`
	SampleEvery float64  `json:"sampleWindowSeconds,omitempty"`
	// Goroutines / GOMAXPROCS are the runtime's own counters.
	Goroutines int `json:"goroutines"`
	GOMAXPROCS int `json:"gomaxprocs"`
	// Heap numbers are runtime.MemStats (live heap and the total Go
	// runtime sys memory — the process's own footprint).
	HeapAllocBytes uint64 `json:"heapAllocBytes"`
	HeapSysBytes   uint64 `json:"heapSysBytes"`
	SysBytes       uint64 `json:"sysBytes"`
	NumGC          uint32 `json:"numGC"`
	// GC pause average over the runtime's bounded ring (nanoseconds).
	GCPauseNsAvg uint64 `json:"gcPauseNsAvg"`
	// Threads is the OS thread count the runtime reports.
	Threads int `json:"osThreads"`
}

// Monitor keeps the previous sample of ONE process for delta math.
// It is owned by the facade instance (never a package global) so every
// shell and test gets its own honest state.
type Monitor struct {
	mu       sync.Mutex
	lastAt   time.Time
	lastCPU  float64
	lastHas  bool
	lastSrc  string
	nowCPUFn func() (float64, string, bool) // test hook
}

// NewMonitor returns a monitor whose CPU-time source is the platform
// implementation.
func NewMonitor() *Monitor {
	return &Monitor{nowCPUFn: processCPUMillis}
}

// Sample takes one observation. The first sample on a monitor is the
// honest baseline (CPUPercent nil + reason); later samples carry the
// real delta over the elapsed wall window.
func (m *Monitor) Sample() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	s := Snapshot{
		CollectedAt:    now.UTC(),
		Goroutines:     runtime.NumGoroutine(),
		GOMAXPROCS:     runtime.GOMAXPROCS(0),
		HeapAllocBytes: ms.HeapAlloc,
		HeapSysBytes:   ms.HeapSys,
		SysBytes:       ms.Sys,
		NumGC:          ms.NumGC,
		Threads:        threadCreateCount(),
	}
	if ms.NumGC > 0 {
		// Average GC pause over the runtime's bounded ring (last 256).
		n := int(ms.NumGC)
		if n > len(ms.PauseNs) {
			n = len(ms.PauseNs)
		}
		total := uint64(0)
		for i := 0; i < n; i++ {
			total += uint64(ms.PauseNs[i])
		}
		s.GCPauseNsAvg = total / uint64(n)
	}

	start, src := perf.ProcessStart()
	s.UptimeSeconds = now.Sub(start).Seconds()
	s.UptimeSource = src

	cpuMillis, cpuSrc, ok := m.nowCPUFn()
	s.CPUMillis = cpuMillis
	s.CPUSource = cpuSrc
	if !ok {
		s.CPUNote = "process CPU time is not readable on this platform: " + cpuSrc
	} else if !m.lastHas || m.lastSrc != cpuSrc {
		s.CPUNote = "baseline sample — sample again for a real CPU-percentage delta"
	} else {
		wall := now.Sub(m.lastAt).Seconds()
		if wall <= 0 {
			s.CPUNote = "sample window too small — sample again"
		} else {
			pct := (cpuMillis - m.lastCPU) / 1000.0 / wall * 100.0
			if pct < 0 {
				pct = 0
			}
			s.CPUPercent = &pct
			s.SampleEvery = wall
		}
	}
	if ok {
		m.lastAt, m.lastCPU, m.lastHas, m.lastSrc = now, cpuMillis, true, cpuSrc
	}
	return s
}
