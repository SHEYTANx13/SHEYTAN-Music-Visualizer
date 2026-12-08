package studio

// variation.go — the per-generation variation seed policy and the
// explicit regenerate action (run-47677074549 mission section 4).
//
// Contract:
//   - A NEW generation of one track draws a fresh crypto/rand variation
//     seed ONCE (mvplan.NewVariationSeed). The seed is mixed into the
//     plan seed at build time and persists INSIDE the plan document,
//     so reopening, re-previewing, continuing or re-exporting that
//     saved generation reproduces the same visual result.
//   - Rebuilding the same generation (app restart, project reopen,
//     re-import of the identical file) reuses the persisted seed —
//     never a silent re-roll.
//   - A user-locked seed (CreationConfig.VariationSeed != 0) overrides
//     everything and makes every rebuild identical (reproducible
//     workflows, tests); the regenerate action refuses while locked.
//   - Randomness only affects creative decisions the plan RNG owns
//     (camera, lighting, element placement). Measured DSP facts
//     (chapters, tempo, duration) are untouched by construction: the
//     plan builder derives them from the analysis before any RNG use.

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/mvplan"
)

// worldPlanDir is the single authority for the world-plan directory
// (same construction as persistWorldPlan in studio.go).
func (s *Studio) worldPlanDir() string {
	return filepath.Join(filepath.Dir(s.cacheDir), "world-plans")
}

// worldPlanPathFor returns the on-disk path of one track's persisted
// world plan (world-plans/<fingerprint>.json) without touching the
// filesystem. Unusable fingerprints return "" (no path exists).
func (s *Studio) worldPlanPathFor(fingerprint string) string {
	if fingerprint == "" {
		return ""
	}
	for _, r := range fingerprint {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return ""
		}
	}
	return filepath.Join(s.worldPlanDir(), fingerprint+".json")
}

// loadPersistedVariationSeed reads the variation seed of the PREVIOUS
// generation of one track from its persisted world plan (if any).
// Returns 0 when no usable persisted generation exists (first
// generation, corrupt/unreadable document) — the caller then draws a
// fresh seed. Safe to call off the studio lock (one small file read).
func (s *Studio) loadPersistedVariationSeed(fingerprint string) uint64 {
	path := s.worldPlanPathFor(fingerprint)
	if path == "" {
		return 0
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var doc struct {
		TrackFingerprint string `json:"trackFingerprint"`
		VariationSeed    uint64 `json:"variationSeed"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return 0
	}
	if doc.TrackFingerprint != fingerprint {
		return 0
	}
	return doc.VariationSeed
}

// resolveVariationSeed applies the mission section-4 seed policy for
// one plan build:
//
//  1. a user-locked seed (CreationConfig.VariationSeed != 0) always
//     wins (reproducible workflows; tests supply fixed seeds here);
//  2. otherwise the persisted generation's seed is reused so an
//     already-created project is never silently re-rolled;
//  3. otherwise (new generation) a fresh crypto/rand seed is drawn
//     once. An entropy failure degrades honestly to the un-varied
//     plan (variation 0) with a note — analysis is never failed by a
//     random-source outage.
//
// The returned reason string lands in the plan Notes for traceability.
func (s *Studio) resolveVariationSeed(fingerprint string) (uint64, string) {
	s.mu.RLock()
	locked := s.creation.VariationSeed
	s.mu.RUnlock()
	if locked != 0 {
		return locked, fmt.Sprintf("per-generation variation seed %d (user-locked in creation settings)", locked)
	}
	if reused := s.loadPersistedVariationSeed(fingerprint); reused != 0 {
		return reused, fmt.Sprintf("per-generation variation seed %d (persisted generation reused; regenerate requests a new variation)", reused)
	}
	fresh, err := mvplan.NewVariationSeed()
	if err != nil {
		return 0, "variation seed unavailable (" + err.Error() + "); the un-varied deterministic plan is used"
	}
	return fresh, fmt.Sprintf("per-generation variation seed %d (fresh generation)", fresh)
}

// RegenerateWorldPlan rebuilds the current track's world plan with a
// FRESH per-generation variation seed (the explicit user-facing
// "another variation" action). The measured analysis and Song DNA are
// reused (no re-analysis); manual choices are untouched; the creative
// remark is re-applied to the new plan; the regenerated document is
// persisted under the same path so every downstream consumer (preview,
// export, OBJ export) sees the new variation. A user-locked variation
// seed is preserved: the action refuses with an actionable message
// instead of overriding the lock.
func (s *Studio) RegenerateWorldPlan() (string, error) {
	s.mu.RLock()
	dna, full, creation := s.dna, s.fullAnalysis, s.creation
	s.mu.RUnlock()
	if dna == nil || full == nil {
		return "", fmt.Errorf("studio: no measured v3 analysis available; import and analyze a track first")
	}
	if creation.VariationSeed != 0 {
		return "", fmt.Errorf("studio: variation seed is locked in the creation settings (set it to 0/auto to unlock variation)")
	}
	vseed, err := mvplan.NewVariationSeed()
	if err != nil {
		return "", fmt.Errorf("studio: regenerate variation seed: %w", err)
	}
	plan, berr := mvplan.BuildWithVariation(dna, full, vseed)
	if berr != nil {
		return "", fmt.Errorf("studio: regenerate world plan: %w", berr)
	}
	if strings.TrimSpace(creation.Remark) != "" {
		if berr := plan.ApplyCreativeBrief(creation.Remark); berr != nil {
			plan.Notes = append(plan.Notes, "creative brief not applied: "+berr.Error())
		}
	}
	plan.Notes = append(plan.Notes, fmt.Sprintf("regenerated with fresh variation seed %d", vseed))
	s.mu.Lock()
	s.worldPlan = plan
	s.mu.Unlock()
	path, perr := s.persistWorldPlan(plan)
	if perr != nil {
		return "", fmt.Errorf("studio: regenerated plan not persisted (non-fatal): %w", perr)
	}
	s.mu.Lock()
	s.worldPlanPath = path
	s.mu.Unlock()
	s.logRuntime(slog.LevelInfo, "worldplan.regenerate",
		fmt.Sprintf("world plan regenerated: variation seed %d, path %s", vseed, path))
	s.emit(Event{Kind: EventWorldPlanRegenerated, Message: fmt.Sprintf("world plan regenerated with variation seed %d: %s", vseed, path)})
	return path, nil
}
