package wails

// service_creation.go — run-47039864151 (task addendum §6): the
// pre-generation video setup facade. The creation workflow UI reads
// the state via GET /api/creation and mutates it ONLY through the
// creation.set command (validated, logged, catalog-canonical). The Go
// side re-validates every field — frontend input is never trusted
// (CreationConfig.Validate produces typed errors for every
// out-of-catalog value).

import (
	"strconv"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/presentation"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/studio"
)

// CreationStateDTO is the /api/creation document: the current setup,
// whether an explicit setup has been saved, and the derived output
// facts (dimensions, export quality preset, audio bitrate) so the UI
// can pre-fill the canonical export form honestly.
type CreationStateDTO struct {
	Config           studio.CreationConfig `json:"config"`
	Saved            bool                  `json:"saved"`
	Width            int                   `json:"width"`
	Height           int                   `json:"height"`
	ExportQuality    string                `json:"exportQuality"`
	AudioBitrate     string                `json:"audioBitrate"`
	WorldPlanApplied bool                  `json:"worldPlanApplied"`
}

// GetCreationState returns the current creation configuration and its
// derived output facts.
func (s *SheytanService) GetCreationState() CreationStateDTO {
	cfg := s.studio.CreationConfig()
	dto := CreationStateDTO{Config: cfg, Saved: s.studio.CreationConfigured()}
	if w, h, err := cfg.Dimensions(); err == nil {
		dto.Width, dto.Height = w, h
	}
	dto.ExportQuality = cfg.QualityPreset()
	dto.AudioBitrate = cfg.AudioBitrate()
	dto.WorldPlanApplied = s.studio.WorldPlan() != nil
	return dto
}

// runCreationSet dispatches creation.set: validate → persist → adopt.
// The studio emits the UI event and the runtime-log record; every
// invalid field is a typed rejection, never a silent default.
func (s *SheytanService) runCreationSet(cmd presentation.CommandID, args commandArgs) error {
	cfg := studio.CreationConfig{
		Aspect:       args.Aspect,
		AspectCustom: args.AspectCustom,
		Resolution:   args.Resolution,
		FPS:          derefIntPtr(args.FPS, 0),
		VideoQuality: args.QualityPreset,
		AudioQuality: args.AudioQuality,
		Remark:       args.Remark,
	}
	saved, err := s.studio.SetCreationConfig(cfg)
	if err != nil {
		return &FacadeError{Command: cmd, Kind: KindRejected,
			Reason: "invalid creation setup: " + err.Error()}
	}
	_ = saved // the state surface (/api/creation + events) carries the result
	return nil
}

// exportAudioBitrate resolves the AAC export bitrate from the SAVED
// creation audio-quality choice (addendum §6.5). Unconfigured state
// returns "" so the export pipeline's own 192k default applies —
// the untouched defaults never silently rewrite export behavior.
func (s *SheytanService) exportAudioBitrate() string {
	if !s.studio.CreationConfigured() {
		return ""
	}
	return s.studio.CreationConfig().AudioBitrate()
}

// derefIntPtr dereferences an optional int argument.
func derefIntPtr(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

// strconv keeps the file self-contained for the derived-facts DTO.
var _ = strconv.Itoa
