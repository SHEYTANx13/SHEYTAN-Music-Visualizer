package mvplan

// brief_test.go — run-47039864151 (addendum §6) fixtures: the remark
// must be real, deterministic generation input — the same remark on
// the same fingerprint always yields the same interpretation, and
// different remarks demonstrably change the plan.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseCreativeBriefDeterministic(t *testing.T) {
	brief := "Calm ocean night; slow drifting waves, soft blue tones."
	a := ParseCreativeBrief(brief)
	for i := 0; i < 10; i++ {
		b := ParseCreativeBrief(brief)
		if a.Theme != b.Theme || a.Mood != b.Mood || a.PulseBias != b.PulseBias ||
			a.DensityBias != b.DensityBias || a.SmoothingBias != b.SmoothingBias ||
			strings.Join(a.Keywords, ",") != strings.Join(b.Keywords, ",") {
			t.Fatalf("brief parsing is not deterministic: %+v vs %+v", a, b)
		}
	}
	if a.Theme != "ocean" {
		t.Fatalf("theme = %q, want ocean", a.Theme)
	}
	if a.Mood != "calm" {
		t.Fatalf("mood = %q, want calm", a.Mood)
	}
	if len(a.Keywords) == 0 {
		t.Fatal("matched keywords must be recorded for user-visible evidence")
	}
}

func TestParseCreativeBriefUnknownWordsChangeNothing(t *testing.T) {
	b := ParseCreativeBrief("Something entirely unmatchable: quixotic zephyr blorps.")
	if b.Theme != "" || b.Mood != "" || b.PulseBias != 0 || b.DensityBias != 0 || b.SmoothingBias != 0 {
		t.Fatalf("unmatchable remark must not invent direction: %+v", b)
	}
}

func TestParseCreativeBriefClampsToTableValues(t *testing.T) {
	b := ParseCreativeBrief("intense fire storm")
	if b.PulseBias <= 0 {
		t.Fatalf("an intense brief must raise the pulse bias, got %+v", b)
	}
	if b.PulseBias > 0.5 || b.DensityBias > 0.5 || b.SmoothingBias < -0.5 {
		t.Fatalf("bias outside the documented range: %+v", b)
	}
}

func TestApplyCreativeBriefRecordsOnPlan(t *testing.T) {
	p := &Plan{TrackFingerprint: "fp", Notes: []string{"seed note"}}
	if err := p.ApplyCreativeBrief("  energetic neon city night drive  "); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if p.CreativeBrief != "energetic neon city night drive" {
		t.Fatalf("brief not bounded/trimmed: %q", p.CreativeBrief)
	}
	if p.Bias == nil || p.Bias.Theme != "neon city" || p.Bias.Mood != "energetic" {
		t.Fatalf("bias missing or wrong: %+v", p.Bias)
	}
	found := false
	for _, n := range p.Notes {
		if strings.Contains(n, "creative brief applied") && strings.Contains(n, "theme=neon city") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the application note is missing from the plan notes: %v", p.Notes)
	}
	// The interpretation must survive the JSON round trip (the plan
	// document is the deliverable other pipelines consume).
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back Plan
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.CreativeBrief != p.CreativeBrief || back.Bias == nil || back.Bias.Theme != "neon city" {
		t.Fatalf("brief/bias lost in the JSON round trip: %+v", back)
	}
}

func TestApplyCreativeBriefEmptyIsError(t *testing.T) {
	p := &Plan{}
	if err := p.ApplyCreativeBrief("   "); err == nil {
		t.Fatal("an empty remark must be a typed error, not silently-stored noise")
	}
	if p.CreativeBrief != "" || p.Bias != nil {
		t.Fatal("a failed application must not mutate the plan")
	}
}

func TestApplyCreativeBriefBoundedAtMaxLen(t *testing.T) {
	p := &Plan{}
	long := strings.Repeat("word ", 1000) // 5000 runes
	if err := p.ApplyCreativeBrief(long); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := len([]rune(p.CreativeBrief)); got > MaxCreativeBriefLen {
		t.Fatalf("remark not bounded: %d > %d", got, MaxCreativeBriefLen)
	}
}
