package studio

// creation.go — run-47039864151 (task addendum §6): the NEW-video
// creation workflow. The essential creative and output specifications
// (aspect ratio, resolution, frame rate, video quality, audio
// quality and the multiline creative remark) are configured BEFORE
// generation starts, saved with the project state and applied
// consistently — the export interface stays final review only (the
// workspace quick controls pre-fill the canonical export selects
// from this configuration; the Go export validation remains
// authoritative).
//
// The remark is meaningful input: ParseCreativeBrief (internal/mvplan)
// derives a deterministic bias set that is applied to the generated
// world plan and — while the user has not hand-customized the
// visualizer — to the render defaults, so preview and export change
// with the remark.

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/mvplan"
)

// CreationConfig is the pre-generation video specification
// (addendum §6 settings 1–6).
type CreationConfig struct {
	// Aspect is one of "16:9", "9:16", "1:1", "4:5" or "custom".
	Aspect string `json:"aspect"`
	// AspectCustom carries the custom ratio "W:H" when Aspect is
	// "custom" (positive integers, ratio within [0.2, 5]).
	AspectCustom string `json:"aspectCustom,omitempty"`
	// Resolution is the target HEIGHT class: "480p", "720p", "1080p",
	// "1440p" or "4k" (2160).
	Resolution string `json:"resolution"`
	// FPS is the exact frame rate: 24, 30 or 60.
	FPS int `json:"fps"`
	// VideoQuality maps onto the export pipeline's CRF presets:
	// standard→compat, high→balanced, maximum→high.
	VideoQuality string `json:"videoQuality"`
	// AudioQuality maps onto the AAC bitrate: standard→128k,
	// high→192k, maximum→320k (an honest re-encode choice — the app
	// never claims upsampling improves the source).
	AudioQuality string `json:"audioQuality"`
	// Remark is the multiline creative description; parsed by
	// mvplan.ParseCreativeBrief into real generation bias.
	Remark string `json:"remark,omitempty"`
	// VariationSeed is the per-generation creative variation seed
	// (run-47677074549 mission section 4). 0 (default) = AUTO: each NEW
	// generation draws a fresh crypto/rand seed that is then persisted
	// with the plan document, so the SAME generation always previews
	// and exports identically. A non-zero value LOCKS the seed: every
	// rebuild uses exactly this seed (reproducible workflows/tests)
	// and the regenerate action refuses while the lock holds.
	VariationSeed uint64 `json:"variationSeed,omitempty"`
}

// MaxCreationRemarkLen mirrors the plan-side bound.
const MaxCreationRemarkLen = 2000

var validCreationAspects = map[string]bool{"16:9": true, "9:16": true, "1:1": true, "4:5": true, "custom": true}
var validCreationResolutions = map[string]bool{"480p": true, "720p": true, "1080p": true, "1440p": true, "4k": true}
var validCreationFPS = map[int]bool{24: true, 30: true, 60: true}
var validCreationVideoQuality = map[string]bool{"standard": true, "high": true, "maximum": true}
var validCreationAudioQuality = map[string]bool{"standard": true, "high": true, "maximum": true}

// creationHeights maps the resolution class to the target height.
var creationHeights = map[string]int{"480p": 480, "720p": 720, "1080p": 1080, "1440p": 1440, "4k": 2160}

// DefaultCreationConfig is the creation state before the user chooses
// (16:9 Full HD 30 fps, high quality, no remark).
func DefaultCreationConfig() CreationConfig {
	return CreationConfig{
		Aspect:       "16:9",
		Resolution:   "1080p",
		FPS:          30,
		VideoQuality: "high",
		AudioQuality: "high",
	}
}

// Normalized trims the fields and bounds the remark length.
func (c CreationConfig) Normalized() CreationConfig {
	c.Aspect = strings.TrimSpace(c.Aspect)
	c.AspectCustom = strings.TrimSpace(c.AspectCustom)
	c.Resolution = strings.TrimSpace(strings.ToLower(c.Resolution))
	c.VideoQuality = strings.TrimSpace(strings.ToLower(c.VideoQuality))
	c.AudioQuality = strings.TrimSpace(strings.ToLower(c.AudioQuality))
	remark := strings.TrimSpace(c.Remark)
	if runes := []rune(remark); len(runes) > MaxCreationRemarkLen {
		remark = strings.TrimSpace(string(runes[:MaxCreationRemarkLen]))
	}
	c.Remark = remark
	return c
}

// Validate reports a typed error for every out-of-catalog field
// (the facade re-validates frontend input in Go — addendum §6).
func (c CreationConfig) Validate() error {
	if !validCreationAspects[c.Aspect] {
		return fmt.Errorf("studio: aspect must be one of 16:9|9:16|1:1|4:5|custom, got %q", c.Aspect)
	}
	if c.Aspect == "custom" {
		if _, _, err := parseCustomAspect(c.AspectCustom); err != nil {
			return err
		}
	}
	if !validCreationResolutions[c.Resolution] {
		return fmt.Errorf("studio: resolution must be one of 480p|720p|1080p|1440p|4k, got %q", c.Resolution)
	}
	if !validCreationFPS[c.FPS] {
		return fmt.Errorf("studio: fps must be one of 24|30|60, got %d", c.FPS)
	}
	if !validCreationVideoQuality[c.VideoQuality] {
		return fmt.Errorf("studio: videoQuality must be one of standard|high|maximum, got %q", c.VideoQuality)
	}
	if !validCreationAudioQuality[c.AudioQuality] {
		return fmt.Errorf("studio: audioQuality must be one of standard|high|maximum, got %q", c.AudioQuality)
	}
	return nil
}

// parseCustomAspect parses and bounds a "W:H" custom aspect ratio.
func parseCustomAspect(s string) (w, h float64, err error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("studio: custom aspect must be W:H (got %q)", s)
	}
	wi, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	hi, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || wi <= 0 || hi <= 0 || wi > 10000 || hi > 10000 {
		return 0, 0, fmt.Errorf("studio: custom aspect must be positive integers W:H (got %q)", s)
	}
	w, h = float64(wi), float64(hi)
	if r := w / h; r < 0.2 || r > 5.0 {
		return 0, 0, fmt.Errorf("studio: custom aspect ratio %g is outside the supported [0.2,5] range", r)
	}
	return w, h, nil
}

// aspectRatio resolves the configured aspect into a width/height
// multiplier.
func (c CreationConfig) aspectRatio() (float64, error) {
	switch c.Aspect {
	case "16:9":
		return 16.0 / 9.0, nil
	case "9:16":
		return 9.0 / 16.0, nil
	case "1:1":
		return 1.0, nil
	case "4:5":
		return 4.0 / 5.0, nil
	case "custom":
		w, h, err := parseCustomAspect(c.AspectCustom)
		if err != nil {
			return 0, err
		}
		return w / h, nil
	default:
		return 0, fmt.Errorf("studio: unknown aspect %q", c.Aspect)
	}
}

// evenRound rounds to the nearest even integer (encoder-friendly
// dimensions; the export pipeline validates 1x1..7680x4320).
func evenRound(v float64) int {
	n := int(math.Round(v))
	if n%2 != 0 {
		n++
	}
	if n < 2 {
		n = 2
	}
	return n
}

// Dimensions computes the exact pixel dimensions for the configured
// aspect + resolution class. The resolution class names the nominal
// dimension (industry convention): landscape/square aspects take it
// as the HEIGHT (16:9 1080p = 1920x1080), portrait aspects take it as
// the WIDTH (9:16 1080p = 1080x1920, 4:5 1440p = 1440x1800) — so the
// configured quality class is never silently cropped or stretched.
// Error when the configuration is invalid or the derived dimensions
// exceed the export bounds.
func (c CreationConfig) Dimensions() (int, int, error) {
	class, ok := creationHeights[c.Resolution]
	if !ok {
		return 0, 0, fmt.Errorf("studio: unknown resolution %q", c.Resolution)
	}
	ar, err := c.aspectRatio()
	if err != nil {
		return 0, 0, err
	}
	var width, height int
	if ar >= 1.0 {
		height = class
		width = evenRound(float64(class) * ar)
	} else {
		width = class
		height = evenRound(float64(class) / ar)
	}
	width, height = evenRound(float64(width)), evenRound(float64(height))
	if width <= 0 || height <= 0 || width > 7680 || height > 4320 {
		return 0, 0, fmt.Errorf("studio: derived dimensions %dx%d exceed the export bounds", width, height)
	}
	return width, height, nil
}

// QualityPreset maps the creation video-quality choice onto the
// export pipeline's CRF presets (the mapping is honest: maximum→high
// CRF quality, high→balanced, standard→compatibility).
func (c CreationConfig) QualityPreset() string {
	switch c.VideoQuality {
	case "maximum":
		return "high"
	case "high":
		return "balanced"
	case "standard":
		return "compat"
	default:
		return ""
	}
}

// AudioBitrate maps the creation audio-quality choice onto the AAC
// bitrate used by the export pipeline (no upsampling claims: the
// source audio is what it is; this chooses the encode bitrate).
func (c CreationConfig) AudioBitrate() string {
	switch c.AudioQuality {
	case "maximum":
		return "320k"
	case "high":
		return "192k"
	case "standard":
		return "128k"
	default:
		return ""
	}
}

const creationConfigFile = "creation.json"

// creationConfigPath is the on-disk location of the creation
// configuration (the app data dir, next to the world plans and the
// PCM cache — one file, overwritten atomically).
func (s *Studio) creationConfigPath() string {
	return filepath.Join(filepath.Dir(s.cacheDir), creationConfigFile)
}

// persistCreationConfig writes the configuration atomically (tmp +
// rename, the same durability contract as persistWorldPlan).
func (s *Studio) persistCreationConfig(cfg CreationConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("studio: creation config JSON: %w", err)
	}
	path := s.creationConfigPath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("studio: creation config write: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("studio: creation config finalize: %w", err)
	}
	return nil
}

// loadCreationConfig adopts a previously saved configuration at
// startup. An unreadable or invalid file is a NON-FATAL, honestly
// logged degradation to the defaults (never a broken launch).
func (s *Studio) loadCreationConfig() {
	raw, err := os.ReadFile(s.creationConfigPath())
	if err != nil {
		return // first run (or cleaned data dir): defaults apply
	}
	var cfg CreationConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		s.logRuntime(slog.LevelWarn, "creation.load", "saved creation config unreadable; defaults apply: "+err.Error())
		return
	}
	cfg = cfg.Normalized()
	if err := cfg.Validate(); err != nil {
		s.logRuntime(slog.LevelWarn, "creation.load", "saved creation config invalid; defaults apply: "+err.Error())
		return
	}
	s.mu.Lock()
	s.creation = cfg
	s.creationSaved = true
	s.mu.Unlock()
}

// CreationConfigured reports whether an explicit creation
// configuration has been saved (never true for the untouched
// defaults). Export defaults may only flow from a SAVED setup.
func (s *Studio) CreationConfigured() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.creationSaved
}
func (s *Studio) CreationConfig() CreationConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.creation
}

// SetCreationConfig validates, persists and adopts the new
// specification. The remark is applied to the current world plan (and
// re-persisted) so the saved plan document always reflects the user's
// creative direction; when the user has not hand-customized the
// visualizer, the parsed biases also adjust the render defaults so
// the remark demonstrably changes preview and export.
func (s *Studio) SetCreationConfig(cfg CreationConfig) (CreationConfig, error) {
	cfg = cfg.Normalized()
	if err := cfg.Validate(); err != nil {
		return DefaultCreationConfig(), err
	}
	if err := s.persistCreationConfig(cfg); err != nil {
		return cfg, err
	}
	s.mu.Lock()
	prev := s.creation
	s.creation = cfg
	s.creationSaved = true
	plan := s.worldPlan
	customized := s.userCustomized
	s.mu.Unlock()

	if plan != nil && cfg.Remark != prev.Remark {
		if berr := plan.ApplyCreativeBrief(cfg.Remark); berr == nil {
			if path, perr := s.persistWorldPlan(plan); perr == nil {
				s.mu.Lock()
				s.worldPlanPath = path
				s.mu.Unlock()
			}
		}
	}
	if !customized {
		s.applyCreationVisualDefaults(cfg.Remark)
	}
	s.logRuntime(slog.LevelInfo, "creation.config",
		fmt.Sprintf("creation settings saved: aspect=%s resolution=%s fps=%d video=%s audio=%s remark=%d chars",
			cfg.Aspect, cfg.Resolution, cfg.FPS, cfg.VideoQuality, cfg.AudioQuality, len([]rune(cfg.Remark))))
	s.emit(Event{Kind: EventCreationConfigured, Message: fmt.Sprintf("video setup saved: %s %s @ %d fps (%s video / %s audio)",
		cfg.Aspect, cfg.Resolution, cfg.FPS, cfg.VideoQuality, cfg.AudioQuality)})
	return cfg, nil
}

// applyCreationVisualDefaults folds the remark's parsed biases into
// the visualizer defaults (only while the user has not customized).
// The visualizer Clamp keeps every field in its valid range.
func (s *Studio) applyCreationVisualDefaults(remark string) {
	if strings.TrimSpace(remark) == "" {
		return
	}
	bias := mvplan.ParseCreativeBrief(remark)
	if bias.PulseBias == 0 && bias.DensityBias == 0 && bias.SmoothingBias == 0 {
		return
	}
	s.mu.Lock()
	c := s.vizConfig
	c.PulseResponse += bias.PulseBias
	c.ParticleDensity += bias.DensityBias
	c.Smoothing += bias.SmoothingBias
	c.Clamp()
	s.vizConfig = c
	s.mu.Unlock()
}
