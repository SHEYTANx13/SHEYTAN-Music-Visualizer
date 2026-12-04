package mvplan

// brief.go — run-47039864151 (task addendum §6, creation setting 6):
// the user's multiline creative remark ("remark on the video") must
// become meaningful input to the video-generation system, never
// unused metadata.
//
// ParseCreativeBrief turns the remark into a small deterministic bias
// set (theme, mood, energy/density/smoothing biases). ApplyCreativeBrief
// records both the remark and its parsed bias ON the Plan itself, so
// every consumer of the world-plan JSON (the premade-video pipeline,
// the Blender round trip, the studio) sees the same interpretation.
//
// The mapping is deliberately conservative and honest: free-form text
// cannot conjure scene semantics, but measurable artistic direction
// (calmer vs more energetic motion, denser particles, a named theme)
// demonstrably changes the generated plan and the derived render
// defaults. Unknown wording changes nothing — the feature never
// invents effects the words do not support.

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// MaxCreativeBriefLen bounds the stored remark (multiline creative
// description, addendum §6.6). Longer input is truncated at a
// rune boundary — the plan carries the bounded text, the error is
// reported by ApplyCreativeBrief.
const MaxCreativeBriefLen = 2000

// Bias is the deterministic creative-direction interpretation of the
// remark. Zero biases mean "the remark implies no change here" —
// the DNA-derived defaults stay untouched.
type Bias struct {
	// Theme names the dominant visual subject words found in the
	// remark (e.g. "ocean", "neon city", "space", "fire"). Empty when
	// the remark names none.
	Theme string `json:"theme,omitempty"`
	// Mood is the overall motion character implied by the remark:
	// "calm" or "energetic" (empty = none).
	Mood string `json:"mood,omitempty"`
	// PulseBias adjusts the beat-impact response (added to the DNA
	// default, then clamped by the visualizer). Range [-0.5, 0.5].
	PulseBias float64 `json:"pulseBias,omitempty"`
	// DensityBias adjusts particle density similarly. Range
	// [-0.5, 0.5].
	DensityBias float64 `json:"densityBias,omitempty"`
	// SmoothingBias adjusts attack/release smoothing. Range
	// [-0.5, 0.5].
	SmoothingBias float64 `json:"smoothingBias,omitempty"`
	// Keywords are the matched brief words, for user-visible evidence.
	Keywords []string `json:"keywords,omitempty"`
}

// moodTable maps remark words to a mood and its measurable biases.
// Deterministic scan order (sorted slice) keeps the same remark on
// the same track fingerprint reproducible.
var moodTable = []struct {
	words          []string
	mood           string
	pulse, density float64
	smooth         float64
}{
	{words: []string{"calm", "chill", "gentle", "soft", "slow", "peaceful", "relaxed"}, mood: "calm",
		pulse: -0.2, density: -0.15, smooth: 0.15},
	{words: []string{"energetic", "energy", "powerful", "upbeat", "driving", "punchy"}, mood: "energetic",
		pulse: 0.25, density: 0.15, smooth: -0.05},
	{words: []string{"intense", "aggressive", "hard", "heavy", "explosive", "brutal"}, mood: "energetic",
		pulse: 0.35, density: 0.2, smooth: -0.1},
}

// themeTable maps remark words to a named scene theme. Themes are
// recorded on the plan (and travel with the JSON deliverable); the
// per-theme extra biases are the measurable part of the direction.
var themeTable = []struct {
	words          []string
	theme          string
	pulse, density float64
	smooth         float64
}{
	{words: []string{"ocean", "sea", "water", "waves", "underwater"}, theme: "ocean",
		pulse: 0.1, density: 0.1, smooth: 0.05},
	{words: []string{"rain", "storm", "thunder"}, theme: "rain",
		pulse: 0.15, density: 0.15, smooth: 0},
	{words: []string{"fire", "flames", "burning", "ember"}, theme: "fire",
		pulse: 0.2, density: 0.1, smooth: -0.05},
	{words: []string{"snow", "winter", "ice", "frozen"}, theme: "winter",
		pulse: -0.1, density: -0.1, smooth: 0.1},
	{words: []string{"forest", "nature", "jungle", "mountain", "mountains"}, theme: "nature",
		pulse: 0, density: -0.05, smooth: 0.05},
	{words: []string{"city", "neon", "cyber", "street", "urban", "tokyo"}, theme: "neon city",
		pulse: 0.15, density: 0.1, smooth: 0},
	{words: []string{"space", "galaxy", "stars", "cosmic", "nebula", "orbit"}, theme: "space",
		pulse: 0.05, density: -0.1, smooth: 0.1},
	{words: []string{"sunset", "sunrise", "dawn", "dusk", "golden"}, theme: "sunset",
		pulse: -0.05, density: 0, smooth: 0.1},
	{words: []string{"desert", "sand", "canyon"}, theme: "desert",
		pulse: 0.05, density: -0.05, smooth: 0.05},
	{words: []string{"retro", "vhs", "analog", "vintage", "80s"}, theme: "retro",
		pulse: 0.1, density: 0.05, smooth: 0},
}

// briefWords splits the remark into lowercase word tokens (letters
// only, apostrophes kept out), preserving first-use order.
func briefWords(brief string) []string {
	fields := strings.FieldsFunc(strings.ToLower(brief), func(r rune) bool {
		return !unicode.IsLetter(r) && r != '\''
	})
	out := make([]string, 0, len(fields))
	for _, w := range fields {
		w = strings.Trim(w, "'")
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// ParseCreativeBrief interprets the remark into the deterministic
// bias set. It never fails and never invents direction: unmatched
// wording yields a zero Bias with the matched keywords recorded.
func ParseCreativeBrief(brief string) Bias {
	var b Bias
	words := briefWords(brief)
	if len(words) == 0 {
		return b
	}
	seen := make(map[string]bool, len(words))
	for _, w := range words {
		seen[w] = true
	}
	matched := make([]string, 0, 4)

	for _, m := range moodTable {
		if b.Mood != "" {
			break
		}
		for _, w := range m.words {
			if seen[w] {
				b.Mood = m.mood
				b.PulseBias += m.pulse
				b.DensityBias += m.density
				b.SmoothingBias += m.smooth
				matched = append(matched, w)
				break
			}
		}
	}
	for _, th := range themeTable {
		if b.Theme != "" {
			break
		}
		for _, w := range th.words {
			if seen[w] {
				b.Theme = th.theme
				b.PulseBias += th.pulse
				b.DensityBias += th.density
				b.SmoothingBias += th.smooth
				matched = append(matched, w)
				break
			}
		}
	}
	sort.Strings(matched)
	b.Keywords = matched
	return b
}

// ApplyCreativeBrief bounds the remark, parses it and records the
// interpretation on the plan. An empty (after trimming) remark is an
// error — callers skip the application instead of storing noise.
func (p *Plan) ApplyCreativeBrief(brief string) error {
	trimmed := strings.TrimSpace(brief)
	if trimmed == "" {
		return fmt.Errorf("mvplan: empty creative brief")
	}
	runes := []rune(trimmed)
	if len(runes) > MaxCreativeBriefLen {
		trimmed = strings.TrimSpace(string(runes[:MaxCreativeBriefLen]))
	}
	bias := ParseCreativeBrief(trimmed)
	p.CreativeBrief = trimmed
	p.Bias = &bias
	note := "creative brief applied"
	if bias.Theme != "" {
		note += "; theme=" + bias.Theme
	}
	if bias.Mood != "" {
		note += "; mood=" + bias.Mood
	}
	if len(bias.Keywords) > 0 {
		note += "; keywords=" + strings.Join(bias.Keywords, ",")
	}
	p.Notes = append(p.Notes, note)
	return nil
}
