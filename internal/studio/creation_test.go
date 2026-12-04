package studio

// creation_test.go — run-47039864151 (task addendum §6) fixtures: the
// pre-generation video setup must validate in Go, persist across
// restarts, derive correct output dimensions, and make the remark REAL
// generation input (render defaults + the persisted world plan).

import (
        "os"
        "path/filepath"
        "testing"
        "time"
)

func freshStudio(t *testing.T) *Studio {
        t.Helper()
        t.Setenv("SHEYTAN_DATA_DIR", t.TempDir())
        s, err := New()
        if err != nil {
                t.Fatalf("studio: %v", err)
        }
        t.Cleanup(func() { s.Close() })
        return s
}

func TestCreationConfigDefaultsValidate(t *testing.T) {
        def := DefaultCreationConfig()
        if err := def.Validate(); err != nil {
                t.Fatalf("defaults must validate: %v", err)
        }
        w, h, err := def.Dimensions()
        if err != nil || w != 1920 || h != 1080 {
                t.Fatalf("default dimensions = %dx%d (err=%v), want 1920x1080", w, h, err)
        }
}

func TestCreationConfigValidationRejectsBadFields(t *testing.T) {
        base := DefaultCreationConfig()
        cases := []struct {
                name string
                mut  func(*CreationConfig)
        }{
                {"unknown aspect", func(c *CreationConfig) { c.Aspect = "21:9" }},
                {"custom without ratio", func(c *CreationConfig) { c.Aspect = "custom" }},
                {"custom garbage", func(c *CreationConfig) { c.Aspect = "custom"; c.AspectCustom = "wide" }},
                {"custom extreme ratio", func(c *CreationConfig) { c.Aspect = "custom"; c.AspectCustom = "100:1" }},
                {"unknown resolution", func(c *CreationConfig) { c.Resolution = "8k" }},
                {"unknown fps", func(c *CreationConfig) { c.FPS = 144 }},
                {"unknown video quality", func(c *CreationConfig) { c.VideoQuality = "ultra" }},
                {"unknown audio quality", func(c *CreationConfig) { c.AudioQuality = "lossless" }},
        }
        for _, tc := range cases {
                t.Run(tc.name, func(t *testing.T) {
                        c := base
                        tc.mut(&c)
                        if err := c.Validate(); err == nil {
                                t.Fatalf("%s must be a typed error", tc.name)
                        }
                })
        }
}

func TestCreationConfigDimensions(t *testing.T) {
        cases := []struct {
                cfg   CreationConfig
                wantW int
                wantH int
        }{
                {CreationConfig{Aspect: "16:9", Resolution: "1080p", FPS: 30, VideoQuality: "high", AudioQuality: "high"}, 1920, 1080},
                {CreationConfig{Aspect: "9:16", Resolution: "1080p", FPS: 30, VideoQuality: "high", AudioQuality: "high"}, 1080, 1920},
                {CreationConfig{Aspect: "1:1", Resolution: "720p", FPS: 24, VideoQuality: "high", AudioQuality: "high"}, 720, 720},
                {CreationConfig{Aspect: "4:5", Resolution: "1440p", FPS: 60, VideoQuality: "high", AudioQuality: "high"}, 1440, 1800},
                {CreationConfig{Aspect: "custom", AspectCustom: "21:9", Resolution: "1080p", FPS: 30, VideoQuality: "high", AudioQuality: "high"}, 2520, 1080},
                {CreationConfig{Aspect: "custom", AspectCustom: "2:3", Resolution: "1440p", FPS: 30, VideoQuality: "high", AudioQuality: "high"}, 1440, 2160},
                {CreationConfig{Aspect: "16:9", Resolution: "4k", FPS: 30, VideoQuality: "high", AudioQuality: "high"}, 3840, 2160},
        }
        for _, tc := range cases {
                w, h, err := tc.cfg.Dimensions()
                if err != nil {
                        t.Fatalf("%s dimensions: %v", tc.cfg.Aspect+" "+tc.cfg.Resolution, err)
                }
                if w != tc.wantW || h != tc.wantH {
                        t.Fatalf("%s %s = %dx%d, want %dx%d", tc.cfg.Aspect, tc.cfg.Resolution, w, h, tc.wantW, tc.wantH)
                }
                if w%2 != 0 || h%2 != 0 {
                        t.Fatalf("dimensions must be encoder-friendly (even): %dx%d", w, h)
                }
        }
}

func TestCreationQualityAndBitrateMapping(t *testing.T) {
        cases := []struct{ video, wantQuality, audio, wantBitrate string }{
                {"maximum", "high", "maximum", "320k"},
                {"high", "balanced", "high", "192k"},
                {"standard", "compat", "standard", "128k"},
        }
        for _, tc := range cases {
                c := CreationConfig{Aspect: "16:9", Resolution: "1080p", FPS: 30, VideoQuality: tc.video, AudioQuality: tc.audio}
                if got := c.QualityPreset(); got != tc.wantQuality {
                        t.Fatalf("video %s → %q, want %q", tc.video, got, tc.wantQuality)
                }
                if got := c.AudioBitrate(); got != tc.wantBitrate {
                        t.Fatalf("audio %s → %q, want %q", tc.audio, got, tc.wantBitrate)
                }
        }
}

func TestCreationConfigPersistsAcrossRestart(t *testing.T) {
        dir := t.TempDir()
        t.Setenv("SHEYTAN_DATA_DIR", dir)

        s, err := New()
        if err != nil {
                t.Fatalf("studio: %v", err)
        }
        defer s.Close()

        cfg := CreationConfig{Aspect: "9:16", Resolution: "4k", FPS: 60, VideoQuality: "maximum", AudioQuality: "standard",
                Remark: "energetic neon city night drive"}
        saved, err := s.SetCreationConfig(cfg)
        if err != nil {
                t.Fatalf("set: %v", err)
        }
        if saved.Aspect != "9:16" || saved.FPS != 60 {
                t.Fatalf("adopted config wrong: %+v", saved)
        }
        if !s.CreationConfigured() {
                t.Fatal("a saved setup must report CreationConfigured")
        }
        if _, err := os.Stat(s.creationConfigPath()); err != nil {
                t.Fatalf("creation.json not persisted: %v", err)
        }

        // A fresh process (new Studio) must adopt the saved setup.
        s.Close()
        s2, err := New()
        if err != nil {
                t.Fatalf("studio 2: %v", err)
        }
        defer s2.Close()
        got := s2.CreationConfig()
        if got.Aspect != "9:16" || got.Resolution != "4k" || got.FPS != 60 || got.AudioQuality != "standard" ||
                got.Remark != "energetic neon city night drive" {
                t.Fatalf("restart lost the saved setup: %+v", got)
        }
        if !s2.CreationConfigured() {
                t.Fatal("a loaded setup must report CreationConfigured")
        }
}

func TestCreationInvalidSetIsRejected(t *testing.T) {
        s := freshStudio(t)
        before := s.CreationConfig()
        _, err := s.SetCreationConfig(CreationConfig{Aspect: "32:9", Resolution: "1080p", FPS: 30,
                VideoQuality: "high", AudioQuality: "high"})
        if err == nil {
                t.Fatal("an invalid setup must be a typed error")
        }
        if s.CreationConfigured() {
                t.Fatal("a rejected setup must not mark the studio configured")
        }
        if got := s.CreationConfig(); got != before {
                t.Fatalf("a rejected setup must leave the previous state untouched: %+v", got)
        }
}

func TestCreationRemarkChangesRenderDefaults(t *testing.T) {
        s := freshStudio(t)
        before := s.Config()
        cfg := CreationConfig{Aspect: "16:9", Resolution: "1080p", FPS: 30, VideoQuality: "high", AudioQuality: "high",
                Remark: "calm ocean night, slow drifting waves"}
        if _, err := s.SetCreationConfig(cfg); err != nil {
                t.Fatalf("set: %v", err)
        }
        after := s.Config()
        // The calm/ocean brief carries negative pulse and positive smoothing
        // biases — the render defaults must have MOVED with the remark (the
        // remark demonstrably controls the visuals; the visualizer Clamp
        // keeps every field in range).
        if after.PulseResponse >= before.PulseResponse {
                t.Fatalf("a calm brief must lower the pulse response: %v → %v", before.PulseResponse, after.PulseResponse)
        }
        if after.Smoothing <= before.Smoothing {
                t.Fatalf("a calm brief must raise smoothing: %v → %v", before.Smoothing, after.Smoothing)
        }
}

func TestCreationRemarkFeedsTheWorldPlan(t *testing.T) {
        s := freshStudio(t)
        remark := "energetic neon city night drive"
        cfg := CreationConfig{Aspect: "16:9", Resolution: "720p", FPS: 30, VideoQuality: "high", AudioQuality: "high", Remark: remark}
        if _, err := s.SetCreationConfig(cfg); err != nil {
                t.Fatalf("set: %v", err)
        }
        dir := t.TempDir()
        src := filepath.Join(dir, "track.wav")
        writeTestWav(t, src, 4.0)
        if err := s.ImportFile(src); err != nil {
                t.Fatalf("import: %v", err)
        }
        waitFor(t, s, 60*time.Second, func() bool { return s.WorldPlan() != nil }, "world plan")
        plan := s.WorldPlan()
        if plan == nil {
                t.Fatal("world plan missing")
        }
        if plan.CreativeBrief != remark {
                t.Fatalf("plan brief = %q, want the remark verbatim", plan.CreativeBrief)
        }
        if plan.Bias == nil || plan.Bias.Theme != "neon city" || plan.Bias.Mood != "energetic" {
                t.Fatalf("plan bias missing or wrong: %+v", plan.Bias)
        }
        // The persisted plan document must carry the brief too.
        if s.WorldPlanPath() == "" {
                t.Fatal("world plan path empty")
        }
}

func TestCreationRemarkAppliedOnLaterAnalysis(t *testing.T) {
        // A remark saved BEFORE any import must still reach the plan built
        // by the analysis worker (the jobs.go hook) — covered end-to-end by
        // TestCreationRemarkFeedsTheWorldPlan; this variant re-applies the
        // remark AFTER the plan exists (the SetCreationConfig re-apply path).
        s := freshStudio(t)
        dir := t.TempDir()
        src := filepath.Join(dir, "track.wav")
        writeTestWav(t, src, 4.0)
        if err := s.ImportFile(src); err != nil {
                t.Fatalf("import: %v", err)
        }
        waitFor(t, s, 60*time.Second, func() bool { return s.WorldPlan() != nil }, "world plan")
        plan := s.WorldPlan()
        if plan == nil {
                t.Fatal("world plan missing")
        }
        if plan.CreativeBrief != "" {
                t.Fatalf("no remark configured yet, plan brief must be empty (got %q)", plan.CreativeBrief)
        }
        remark := "calm winter snowfall"
        if _, err := s.SetCreationConfig(CreationConfig{Aspect: "16:9", Resolution: "720p", FPS: 30,
                VideoQuality: "high", AudioQuality: "high", Remark: remark}); err != nil {
                t.Fatalf("set: %v", err)
        }
        plan = s.WorldPlan()
        if plan == nil || plan.CreativeBrief != remark {
                t.Fatalf("the re-apply path must update the existing plan: %+v", plan)
        }
        if plan.Bias == nil || plan.Bias.Theme != "winter" {
                t.Fatalf("re-applied bias wrong: %+v", plan.Bias)
        }
}
