package wails

// service_performance.go — the ON-DEMAND runtime performance surface
// (run 46188188887 task: "give the app ability to read system info and
// show the performance on the system based on the user ask").
//
// Contract: sampling happens ONLY when this endpoint is called (the
// Diagnostics pane's explicit "Sample performance now" button). There
// is no background sampler, no ticker, no automatic probing. The
// internal/perfmon monitor keeps the previous sample so the second and
// later samples report a REAL CPU-percentage delta over the elapsed
// wall window; the first sample honestly reports itself as the
// baseline. Static machine facts (CPU model, total RAM, OS) stay in
// the System pane (/api/system); this surface is THIS PROCESS at this
// moment.

import "github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/perfmon"

// perfMonitor returns the instance monitor (lazily built; instance
// state like every other facade surface — never a package global).
func (s *SheytanService) perfMonitor() *perfmon.Monitor {
	s.perfOnce.Do(func() { s.perfMon = perfmon.NewMonitor() })
	return s.perfMon
}

// SamplePerformance takes one on-demand performance observation.
func (s *SheytanService) SamplePerformance() perfmon.Snapshot {
	return s.perfMonitor().Sample()
}
