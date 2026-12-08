// jobs.go — studio-side wiring of the single bounded work scheduler
// (internal/jobs) and the bounded play-event dispatcher.
//
// Routing map (Section 2.2 queue classes):
//
//	media import (decode to canonical PCM)  -> AUDIO_ANALYSIS  (CPU-heavy)
//	DSP/Song-DNA analysis                   -> AUDIO_ANALYSIS  (CPU-heavy)
//	first-play preparation (device open +
//	canonical cache open)                   -> INTERACTIVE_IO
//	offline export                          -> EXPORT          (CPU-heavy, 1+1)
//	maintenance (cache cleanup etc.)        -> MAINTENANCE
//
// The real-time audio callback/device thread and the UI event loop are
// NOT routed through the scheduler (classes A/B): the transport keeps
// owning the audio clock, Fyne keeps owning the UI thread.
//
// The play-event sink previously received every event on a fresh
// goroutine; it now runs on ONE dispatcher goroutine with a bounded
// buffer. On overflow the event is delivered inline (never dropped
// silently, never an unbounded goroutine per event) — the
// play.no-track/play.failed/play.eos lifecycle contract is preserved.
package studio

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/audio"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/dsp"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/jobs"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/mvplan"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/playback"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/songdna"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/visualizer"
)

// playEventBuffer bounds the queued play-lifecycle events between the
// transport/studio producers and the single sink dispatcher.
const playEventBuffer = 256

// initScheduler creates the process-wide bounded scheduler with its
// job journal under the app-owned cache directory and starts the
// bounded play-event dispatcher.
func (s *Studio) initScheduler() error {
	sched, err := jobs.New(jobs.Config{
		JournalPath:  filepath.Join(s.cacheDir, "job-journal.jsonl"),
		DrainTimeout: 5 * time.Second,
	})
	if err != nil {
		return err
	}
	s.sched = sched
	s.playEvents = make(chan playback.PlayEvent, playEventBuffer)
	s.playSinkStop = make(chan struct{})
	s.playSinkDone = make(chan struct{})
	go s.playEventLoop()
	return nil
}

// playEventLoop is the single bounded dispatcher for play lifecycle
// events. It exits when the studio closes.
func (s *Studio) playEventLoop() {
	defer close(s.playSinkDone)
	for {
		select {
		case ev := <-s.playEvents:
			s.deliverPlayEvent(ev)
		case <-s.playSinkStop:
			return
		}
	}
}

// deliverPlayEvent invokes the sink with containment (a panicking sink
// must never take down the dispatcher or the app).
func (s *Studio) deliverPlayEvent(ev playback.PlayEvent) {
	s.mu.RLock()
	sink := s.playSink
	s.mu.RUnlock()
	if sink == nil {
		return
	}
	// Run 46691002667 comprehensive logging: a contained sink panic
	// and every terminal play outcome land in the runtime log —
	// containment is never silent anymore.
	defer func() {
		if r := recover(); r != nil {
			s.logRuntime(slog.LevelError, "play.sink.panic",
				fmt.Sprintf("play-event sink panicked and was contained: %v", r))
		}
	}()
	switch ev.Kind {
	case playback.EvFailed:
		msg := "playback failed"
		if ev.Err != nil {
			msg = fmt.Sprintf("playback failed: %v", ev.Err)
		}
		if ev.Detail != "" {
			msg += " (" + ev.Detail + ")"
		}
		s.logRuntime(slog.LevelError, "play.failed", msg)
	case playback.EvSupersededPlay:
		s.logRuntime(slog.LevelWarn, "play.superseded",
			"play request superseded by a concurrent import"+detailSuffix(ev.Detail))
	case playback.EvDeviceSelected:
		s.logRuntime(slog.LevelInfo, "play.device",
			"audio device selected"+detailSuffix(ev.Detail))
	}
	sink(ev)
}

// detailSuffix appends a bounded detail clause when present.
func detailSuffix(detail string) string {
	if detail == "" {
		return ""
	}
	return " (" + detail + ")"
}

// stopPlayEventLoop stops the dispatcher with a bounded wait.
func (s *Studio) stopPlayEventLoop() {
	select {
	case <-s.playSinkStop:
		return // already stopped
	default:
	}
	close(s.playSinkStop)
	select {
	case <-s.playSinkDone:
	case <-time.After(time.Second):
	}
}

// runImportJob is the import worker body (AUDIO_ANALYSIS lane): decode
// the source into the canonical PCM cache, swap the studio track, and
// start the follow-up analysis. The studio "importing" single-flight
// flag is released on every path.
func (s *Studio) runImportJob(ctx context.Context, path string, h *jobs.JobHandle) {
	defer func() {
		s.mu.Lock()
		s.importing = false
		s.importCancel = nil
		s.mu.Unlock()
	}()
	start := time.Now()
	track, err := audio.Import(ctx, path, s.cache, func(done, total uint64) {
		p := 0.0
		if total > 0 {
			p = float64(done) / float64(total) * 100
		}
		if h != nil {
			h.ReportProgress("decoding", done, total)
		}
		s.emit(Event{Kind: EventImportProgress, Progress: p})
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			s.emit(Event{Kind: EventImportFailed, Message: "import cancelled"})
			return
		}
		s.emit(Event{Kind: EventImportFailed, Message: err.Error()})
		return
	}
	s.mu.Lock()
	s.track = track
	s.analysis = nil
	s.dna = nil
	s.worldPlan = nil
	// New track: the old transport's PCM source is stale. Drop it so
	// the next Play creates a transport for the NEW fingerprint
	// (stale-track playback fixture: a track switch must never keep
	// playing the previous track's cache).
	stale := s.transport
	s.transport = nil
	s.importing = false
	s.importCancel = nil
	s.mu.Unlock()
	if stale != nil {
		_ = stale.Close() // idempotent, thread-safe
	}
	// Disk-budget housekeeping (run 45182658992 data-management): the
	// canonical PCM cache is swept of orphaned cache families (tracks
	// no longer loaded), oldest first, until the byte budget holds.
	// Best-effort and honest: the outcome is reported, never silent,
	// and a failure never fails the import itself.
	if removed, freed, serr := s.cache.Sweep(map[string]struct{}{track.Fingerprint: {}}, audio.CacheBudgetBytes); serr != nil {
		s.emit(Event{Kind: EventImportDone, Message: fmt.Sprintf("cache housekeeping failed (non-fatal): %v", serr)})
	} else if removed > 0 {
		s.emit(Event{Kind: EventImportDone, Message: fmt.Sprintf("cache housekeeping: removed %d orphaned cache file(s), freed %d bytes", removed, freed)})
	}
	// Pre-arm the analysis terminal-state signal BEFORE the import-done
	// event fires: observers that await cache-file quiescence after an
	// import (tests touching cache files, Close) see a live signal they
	// can await — startAnalysis adopts it and the analysis worker closes
	// it exactly once, after every cache file handle it owns is closed.
	s.mu.Lock()
	s.analysisDone = make(chan struct{})
	s.mu.Unlock()
	s.emit(Event{
		Kind:    EventImportDone,
		Message: fmt.Sprintf("%s · %s · %s (imported in %s)", track.SourceName, track.Metadata.FormatText, track.Metadata.DurationText, time.Since(start).Round(time.Millisecond)),
		Payload: track,
	})
	s.startAnalysis(track)
}

// runAnalysisJob is the DSP/Song-DNA analysis worker body
// (AUDIO_ANALYSIS lane).
func (s *Studio) runAnalysisJob(ctx context.Context, h *jobs.JobHandle) {
	start := time.Now()
	track := s.Track()
	if track == nil {
		s.emit(Event{Kind: EventAnalysisFailed, Message: "analysis skipped: track is no longer loaded"})
		return
	}
	if h != nil {
		h.ReportProgress("analyzing", 0, 0) // indeterminate stage
	}
	res, err := s.analyzeTrack(ctx, track)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			s.emit(Event{Kind: EventAnalysisFailed, Message: "analysis cancelled"})
		} else {
			s.emit(Event{Kind: EventAnalysisFailed, Message: err.Error()})
		}
		return
	}
	s.mu.Lock()
	s.analysis = res
	cfg := s.vizConfig
	seed := s.dnaSeedFor()
	s.mu.Unlock()
	// PRIORITY-D: v2 DNA derives from the full measured analysis when
	// available (nil full → the v1 legacy derivation still applies).
	var full *dsp.Analysis
	s.mu.RLock()
	full = s.fullAnalysis
	s.mu.RUnlock()
	var dna *songdna.DNA
	if full != nil {
		dna = songdna.DeriveFromAnalysis(track.Fingerprint, full, seed)
	} else {
		dna = songdna.Derive(track.Fingerprint, res, seed)
	}
	// Run-47677074549 (mission section 4): resolve the per-generation
	// variation seed BEFORE any studio lock is held. The resolve path
	// takes its own short RLock (creation config) and reads the
	// persisted generation document — it must NEVER run inside the
	// s.mu critical section below (the studio RWMutex is not
	// reentrant; RLock under Lock deadlocks the analysis lane).
	// Locked seed > persisted generation seed > fresh crypto/rand
	// seed; an entropy failure degrades to the un-varied plan with a
	// note.
	varSeed, varReason := s.resolveVariationSeed(track.Fingerprint)
	s.mu.Lock()
	s.dna = dna
	// Per-track premade music-video world (run 45097038674 feature):
	// derived from the measured v3 analysis + DNA, deterministic per
	// fingerprint. Legacy-only analyses keep a nil plan (the UI reports
	// that honestly rather than building a world without measurements).
	if full != nil {
		if plan, perr := mvplan.BuildWithVariation(dna, full, varSeed); perr == nil {
			// Run-47039864151 (task addendum §6): the creation remark is
			// REAL generation input — the parsed creative brief lands on
			// the fresh plan BEFORE it is persisted, so the saved plan
			// document (and every consumer) carries the user's
			// direction. An unusable remark degrades to an honest note
			// on the plan, never a silent drop.
			if strings.TrimSpace(varReason) != "" {
				plan.Notes = append(plan.Notes, varReason)
			}
			if strings.TrimSpace(s.creation.Remark) != "" {
				if berr := plan.ApplyCreativeBrief(s.creation.Remark); berr != nil {
					plan.Notes = append(plan.Notes, "creative brief not applied: "+berr.Error())
				}
			}
			s.worldPlan = plan
		} else {
			s.worldPlan = nil
		}
	} else {
		s.worldPlan = nil
	}
	// adopt DNA artistic defaults when the user has not customized
	if !s.userCustomized {
		cfg.Mode = visualizer.Mode(dna.DefaultMode)
		cfg.ParticleDensity = dna.ParticleDensity
		cfg.PulseResponse = dna.PulseResponse
		cfg.Smoothing = dna.Smoothing
		cfg.SpectrumTilt = dna.SpectrumTilt
		if track.Metadata.TagTitle == "" {
			cfg.TitleText = track.SourceName
		}
		s.vizConfig = cfg
	}
	s.mu.Unlock()
	// Persist the per-track world plan (run 45182658992): one JSON
	// document under world-plans/<fingerprint>.json, overwritten on
	// rebuild. The document is the deliverable a per-track premade
	// music video consumes (and the input of --world-export-obj for
	// Blender round trips). Honest outcome either way; the analysis
	// itself already succeeded.
	if plan := s.WorldPlan(); plan != nil {
		if path, perr := s.persistWorldPlan(plan); perr == nil {
			s.mu.Lock()
			s.worldPlanPath = path
			s.mu.Unlock()
			s.emit(Event{Kind: EventAnalysisDone, Message: "world plan saved: " + path})
		} else {
			s.emit(Event{Kind: EventAnalysisDone, Message: "world plan not saved (non-fatal): " + perr.Error()})
		}
	}
	s.emit(Event{Kind: EventAnalysisDone, Message: fmt.Sprintf("analysis done in %s — %s", time.Since(start).Round(time.Millisecond), dna.Descriptor)})
	s.emit(Event{Kind: EventPlaybackChanged})
}

// runFirstPlayJob is the first-play preparation worker body
// (INTERACTIVE_IO lane): device open + canonical PCM cache open off
// the UI thread, with every outcome reported through the play sink.
func (s *Studio) runFirstPlayJob(ctx context.Context) {
	defer func() {
		s.mu.Lock()
		s.preparingPlay = false
		s.mu.Unlock()
		s.emit(Event{Kind: EventPlaybackChanged})
	}()
	// Open the audio device BEFORE taking the studio lock: ensureOutput
	// locks s.mu inside sync.Once.Do, and Go mutexes are not
	// reentrant — calling it while holding s.mu self-deadlocks the
	// first play (the app(6).log silent-death root cause).
	s.ensureOutput()
	s.mu.Lock()
	tr, err := s.newTransportLocked()
	var fp string
	if s.track != nil {
		fp = s.track.Fingerprint
	}
	s.mu.Unlock()
	if err != nil {
		s.emitPlayEvent(playback.PlayEvent{Kind: playback.EvFailed, Err: err,
			Detail: "stage=open-transport (audio device open or canonical PCM cache read)"})
		return
	}
	if err := tr.Play(); err != nil {
		if errors.Is(err, playback.ErrClosed) {
			s.emitPlayEvent(playback.PlayEvent{Kind: playback.EvSupersededPlay, Err: err,
				Detail: "a concurrent track import superseded this play request"})
			return
		}
		s.emitPlayEvent(playback.PlayEvent{Kind: playback.EvFailed, Err: err,
			Detail: "stage=play (device pipeline start)"})
		return
	}
	// Play entered Priming with the player spawned: the session/
	// generation ID is now allocated and non-zero.
	clock := tr.Clock()
	s.emitPlayEvent(playback.PlayEvent{Kind: playback.EvSessionCreated, Session: clock.Session,
		Detail: "fingerprint=" + fp})
	// Device truth (never claims a real device before one is proven).
	if s.DeviceReal() {
		s.emitPlayEvent(playback.PlayEvent{Kind: playback.EvDeviceSelected, Session: clock.Session,
			Detail: "backend=oto;device=real"})
	} else {
		s.emitPlayEvent(playback.PlayEvent{Kind: playback.EvDeviceSelected, Session: clock.Session,
			Detail: "backend=silent(fallback);reason=" + s.OutputReason()})
	}
}

// JobsOverview is the Job Center data model: live jobs plus lane
// metrics. The UI renders this; it never blocks the UI thread (all
// fields are copied snapshots).
type JobsOverview struct {
	Metrics jobs.Metrics
	Live    []jobs.JobSnapshot
}

// JobsOverview returns the current scheduler state for the Job Center
// and diagnostics surfaces.
func (s *Studio) JobsOverview() JobsOverview {
	if s.sched == nil {
		return JobsOverview{Metrics: jobs.Metrics{Lanes: map[jobs.Lane]jobs.LaneMetrics{}}}
	}
	return JobsOverview{Metrics: s.sched.Snapshot(), Live: s.sched.LiveJobs()}
}

// CancelJob cancels a scheduler job by ID (Job Center action). It
// returns false for unknown or already-terminal jobs.
func (s *Studio) CancelJob(id uint64) bool {
	if s.sched == nil {
		return false
	}
	return s.sched.Cancel(id)
}

// SetSchedulerPressure forwards a measured pressure level to the
// resource governor (audio underruns / UI frame-time rise). See
// jobs.Scheduler.SetPressure for the contract.
func (s *Studio) SetSchedulerPressure(level int) {
	if s.sched != nil {
		s.sched.SetPressure(level)
	}
}
