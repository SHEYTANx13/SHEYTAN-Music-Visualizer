//go:build nofakecgo && !android && !ios && !js && !wasm

package render

// cgoruntime_provider.go — cgo-runtime provider for the pure-Go
// (CGO_ENABLED=0) link profile, run 50205916930 repair.
//
// This profile links the native GoGPU renderer (github.com/gogpu/wgpu,
// which drives github.com/go-webgpu/goffi) together with the Wails v3
// purego shell into ONE CGO_ENABLED=0 binary. Both goffi and
// ebitengine/purego ship their own internal/fakecgo, so the linker
// rejects the pair with `duplicated definition of symbol _cgo_init`
// (go-webgpu/goffi#22). The upstream-documented resolution is
// `-tags nofakecgo`: goffi drops its fakecgo copy and REUSES the
// cgo runtime that purego supplies to the same binary.
//
// The product shell (cmd/app-wails) already imports purego through
// Wails, so the app binary links unchanged. Every OTHER binary that
// pulls this package in — including every `go test` binary of this
// package and of its importers — must carry the provider too, or the
// link fails with `relocation target crosscall2 not defined`
// (goffi's callback trampolines need a cgo runtime under nofakecgo).
// This blank import is that contract, pinned where the goffi stack
// enters the module, so the nofakecgo profile links identically in
// product binaries, test binaries and future importers.
//
// Excluded where purego itself is not a platform: android (goffi ships
// its own android fakecgo there), iOS (not a supported product target)
// and the wasm/browser targets (no goffi FFI at all). Under
// CGO_ENABLED=1 the purego fakecgo is excluded by the toolchain and
// the real runtime/cgo serves both stacks, so this file is inert.
//
// NOTE: the runtime cgo availability under nofakecgo is provided by
// purego's fakecgo; hardware GPU library loading (Vulkan/DX12/Metal/
// GLES dlopen) therefore works in exactly this profile. The
// `goffi_static` CGO_ENABLED=1 profile keeps the real cgo runtime but
// disables dynamic loading (upstream ErrStaticBuild), so its hardware
// backends compile in but cannot load drivers — the renderer falls
// back honestly (software backend / CPU) and never mislabels itself.
import _ "github.com/ebitengine/purego"
