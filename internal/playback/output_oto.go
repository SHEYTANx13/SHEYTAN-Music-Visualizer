//go:build !android || cgo

// Oto speaker driver for every platform that can link it: Windows,
// Linux, macOS, and Android NDK builds (android with cgo enabled).
// The android && !cgo lane uses output_oto_nocgo.go instead (run
// 50245688224: upstream oto/v3 v3.5.1 drives Android audio through the
// cgo oboe bindings, so the pure-Go android cross-compile cannot link
// this file; see ErrAudioOutputUnavailableWithoutCGO).

package playback

import (
	"fmt"
	"io"

	"github.com/ebitengine/oto/v3"
)

// OtoOutput is the real Oto device output. One context per process;
// the context lives as long as the process (oto forbids closing and
// recreating contexts), so Close is a no-op that only suspends.
type OtoOutput struct {
	ctx *oto.Context
}

// NewOtoOutput creates the process-wide Oto context at the canonical
// rate. It fails honestly when no audio device is available.
// NewOtoOutput creates the process-wide Oto context at the canonical
// rate. It fails honestly when no audio device is available. The
// concrete return type satisfies Output; callers hold the interface.
func NewOtoOutput() (Output, error) {
	op := &oto.NewContextOptions{}
	op.SampleRate = SampleRate
	op.ChannelCount = Channels
	op.Format = oto.FormatFloat32LE
	ctx, ready, err := oto.NewContext(op)
	if err != nil {
		return nil, fmt.Errorf("playback: oto context: %w", err)
	}
	<-ready
	// oto v3 reports asynchronous device setup failures through
	// ctx.Err() after the ready channel closes (e.g. both PulseAudio
	// and ALSA unavailable). Without this check a device-less
	// machine got a "real" output that silently played nothing while
	// the UI reported DeviceReal=true — the documented silent
	// fallback was defeated (run 43541087097 repair).
	if aerr := ctx.Err(); aerr != nil {
		return nil, fmt.Errorf("playback: no audio device: %w", aerr)
	}
	return &OtoOutput{ctx: ctx}, nil
}

// realDevice is the transport's honesty marker: only the real Oto
// device output implements it (SilentOutput and the android no-cgo
// stub do not), so Transport.Clock can report DeviceReal truthfully
// without referencing the concrete type.
func (o *OtoOutput) realDevice() bool { return true }

func (o *OtoOutput) NewPlayer(r io.Reader) Player { return o.ctx.NewPlayer(r) }
func (o *OtoOutput) Close() error                 { return o.ctx.Suspend() }
