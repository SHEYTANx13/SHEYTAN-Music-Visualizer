//go:build android && !cgo

// Honest no-cgo android audio-output stub (run 50245688224 / NEXT-002
// repair). upstream ebitengine/oto/v3 v3.5.1 selects its Android driver
// from the cgo oboe bindings (driver_android.go), which do not compile
// under CGO_ENABLED=0: the previously unconditional oto import broke
// the pure-Go android cross-compile with "oboe.Play/Suspend/Resume
// undefined". This stub keeps the full pure-Go android build (decoding,
// DSP, Song DNA, WGSL rendering, export) 100% functional; the studio
// falls back to SilentOutput and records the exact reason.

package playback

// NewOtoOutput always fails on android with CGO_ENABLED=0: real oto/v3
// speaker playback requires the cgo oboe driver (build with the NDK and
// cgo enabled for a full playback APK). The error is the typed
// ErrAudioOutputUnavailableWithoutCGO so callers can branch on it.
func NewOtoOutput() (Output, error) {
	return nil, ErrAudioOutputUnavailableWithoutCGO
}
