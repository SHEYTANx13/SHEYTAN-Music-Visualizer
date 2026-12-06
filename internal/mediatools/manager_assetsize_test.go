package mediatools

// manager_assetsize_test.go — run 47455975180 (task §4) regression
// fixtures: the update CHECK must resolve the authoritative download
// size of the pinned asset BEFORE any download starts (success, range
// fallback, one-pack-serves-both-components, unavailable metadata,
// stale-value clearing, ready-needs-no-size, and the Content-Range
// parser).

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// pinTestPlatform pins the manager's platform resolution to linux/amd64
// - the only platform the test manifests in this file carry - for the
// duration of one test. Run 47535895936 root cause: without the pin,
// the fixtures below resolved the HOST platform (windows/amd64 on
// build-windows, darwin/arm64 on build-macos), PackFor found no pack
// and New failed the manager, failing the whole go-test gate on both
// lanes while build-linux stayed green. The pin follows the same
// convention as the pre-existing fixtures in manager_test.go.
func pinTestPlatform(t *testing.T) {
	t.Helper()
	oldGOOS, oldArch := runtimeGOOS, runtimeArch
	runtimeGOOS, runtimeArch = "linux", "amd64"
	t.Cleanup(func() { runtimeGOOS, runtimeArch = oldGOOS, oldArch })
}

// assetManager builds a Manager pinned to a custom handler with the
// standard linux/amd64 test pack and injectable verification. archive
// may be nil (no servable body needed).
func assetManager(t *testing.T, handler http.HandlerFunc) *Manager {
	t.Helper()
	pinTestPlatform(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(handler))
	t.Cleanup(srv.Close)
	pack := testPack()
	pack.ArchiveFormat = "zip"
	pack.URL = srv.URL + "/pack.zip"
	m := New(Options{
		DataRoot: t.TempDir(),
		client:   srv.Client(),
		manifest: func() (Manifest, error) {
			return Manifest{Schema: SchemaVersion, Updated: "test", Platforms: map[string]PlatformPack{
				"linux/amd64": pack,
			}}, nil
		},
		verify: func(PlatformPack, string) (VerifyResult, error) {
			return VerifyResult{Version: "ffmpeg version n-test", Encoders: []string{"aac", "libx264", "libx265"}}, nil
		},
	})
	return m
}

// The happy path: the pinned origin answers HEAD with a real
// Content-Length; the size must appear in the check snapshot BEFORE any
// download starts, for BOTH components (one pack serves FFmpeg and
// FFprobe — the combined total is the single asset size, not the sum).
func TestCheckForUpdateProbesAssetSize(t *testing.T) {
	const assetLen = 123456
	m := assetManager(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "123456")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	snap, err := m.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if snap.State != StateNotInstalled {
		t.Fatalf("state %q, want not-installed", snap.State)
	}
	if !snap.AssetSizeKnown {
		t.Fatalf("asset size must be known after check (detail: %q)", snap.AssetSizeDetail)
	}
	if snap.AssetBytes != assetLen {
		t.Fatalf("asset bytes %d, want %d", snap.AssetBytes, assetLen)
	}
	if snap.AssetSizeDetail != "" {
		t.Fatalf("a known size must not carry an unknown-state detail, got %q", snap.AssetSizeDetail)
	}
}

// The fallback path: HEAD answers without a usable length, the ranged
// GET answers 206 with Content-Range "bytes 0-0/TOTAL".
func TestCheckForUpdateAssetSizeRangeFallback(t *testing.T) {
	const total = 9876543
	m := assetManager(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			w.WriteHeader(http.StatusOK) // no Content-Length
		case http.MethodGet:
			if r.Header.Get("Range") == "bytes=0-0" {
				w.Header().Set("Content-Range", "bytes 0-0/9876543")
				w.WriteHeader(http.StatusPartialContent)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	snap, err := m.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !snap.AssetSizeKnown || snap.AssetBytes != total {
		t.Fatalf("range fallback failed: known=%v bytes=%d want %d", snap.AssetSizeKnown, snap.AssetBytes, total)
	}
}

// Unavailable metadata must produce the explicit unknown state — never
// zero masquerading as a size and never a stale previous value.
func TestCheckForUpdateAssetSizeUnknownWhenMetadataMissing(t *testing.T) {
	m := assetManager(t, func(w http.ResponseWriter, r *http.Request) {
		// Nothing the probe can use: 204 everywhere, no lengths.
		w.WriteHeader(http.StatusNoContent)
	})
	snap, err := m.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if snap.AssetSizeKnown {
		t.Fatal("size must be unknown when the origin provides no metadata")
	}
	if snap.AssetBytes != 0 {
		t.Fatalf("unknown size must not carry a stale byte value, got %d", snap.AssetBytes)
	}
	if snap.AssetSizeDetail == "" {
		t.Fatal("unknown size must carry an explicit honest detail")
	}
}

// A new check must CLEAR a previously known size before probing: the
// first check resolves it, the second fails and must leave the unknown
// state, not the first value.
func TestCheckForUpdateClearsStaleAssetSize(t *testing.T) {
	var headMode int32 // 0: good HEAD, 1: unusable
	m := assetManager(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead && atomic.LoadInt32(&headMode) == 0 {
			w.Header().Set("Content-Length", "55555")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	snap1, err := m.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("first check: %v", err)
	}
	if !snap1.AssetSizeKnown || snap1.AssetBytes != 55555 {
		t.Fatalf("first check must resolve the size, got known=%v bytes=%d", snap1.AssetSizeKnown, snap1.AssetBytes)
	}
	atomic.StoreInt32(&headMode, 1)
	snap2, err := m.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("second check: %v", err)
	}
	if snap2.AssetSizeKnown || snap2.AssetBytes != 0 {
		t.Fatalf("stale size must be cleared when the probe fails: known=%v bytes=%d", snap2.AssetSizeKnown, snap2.AssetBytes)
	}
}

// A ready installation needs no download: no size is probed at all
// (and no unknown detail is attached — nothing is applicable).
func TestCheckForUpdateReadyNeedsNoSize(t *testing.T) {
	pinTestPlatform(t)
	// Build the installable archive for the pinned pack FIRST so its
	// digest can be pinned in the manifest (Install verifies it).
	pack := testPack()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		pack.FFmpegPath:  "ffmpeg-fake",
		pack.FFprobePath: "ffprobe-fake",
	} {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := buf.Bytes()
	sum := sha256.Sum256(archive)
	pack.SHA256 = hex.EncodeToString(sum[:])
	pack.ArchiveFormat = "zip"

	var probes int32
	handler := func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&probes, 1)
		if r.Method == http.MethodHead {
			// Would be usable if ever probed — it must NOT be.
			w.Header().Set("Content-Length", "123456")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archive)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(handler))
	t.Cleanup(srv.Close)
	pack.URL = srv.URL + "/pack.zip"
	m := New(Options{
		DataRoot: t.TempDir(),
		client:   srv.Client(),
		manifest: func() (Manifest, error) {
			return Manifest{Schema: SchemaVersion, Updated: "test", Platforms: map[string]PlatformPack{
				"linux/amd64": pack,
			}}, nil
		},
		verify: func(PlatformPack, string) (VerifyResult, error) {
			return VerifyResult{Version: "ffmpeg version n-test", Encoders: []string{"aac", "libx264", "libx265"}}, nil
		},
	})
	_ = pack

	if err := m.Install(context.Background()); err != nil {
		t.Fatalf("install: %v", err)
	}
	probesBefore := atomic.LoadInt32(&probes)
	snap, err := m.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if snap.State != StateReady {
		t.Fatalf("state %q, want ready", snap.State)
	}
	if snap.AssetSizeKnown {
		t.Fatal("a ready installation must not report a size to download")
	}
	if snap.AssetSizeDetail != "" {
		t.Fatalf("ready state must carry no unknown-size detail, got %q", snap.AssetSizeDetail)
	}
	if got := atomic.LoadInt32(&probes); got != probesBefore {
		t.Fatalf("the ready check must not probe the asset at all: %d metadata requests appeared", got-probesBefore)
	}
}

// Run 47535895936 regression: the fixtures above must not depend on the
// HOST platform. This simulates a windows/amd64 host - the platform the
// hosted build-windows lane actually runs on - around the SAME helper
// path every other fixture uses: with the platform pin inside
// assetManager, the manager still resolves the linux/amd64 test pack
// and the probe still answers. Pre-fix this fixture fails on ANY host,
// because New resolves the simulated windows host and finds no pack.
func TestAssetSizeFixturesIndependentOfHostPlatform(t *testing.T) {
	oldGOOS, oldArch := runtimeGOOS, runtimeArch
	runtimeGOOS, runtimeArch = "windows", "amd64"
	t.Cleanup(func() { runtimeGOOS, runtimeArch = oldGOOS, oldArch })
	const assetLen = 4242
	m := assetManager(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "4242")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	snap, err := m.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("check on simulated non-linux host: %v", err)
	}
	if !snap.AssetSizeKnown || snap.AssetBytes != assetLen {
		t.Fatalf("probe on simulated non-linux host: known=%v bytes=%d want %d", snap.AssetSizeKnown, snap.AssetBytes, assetLen)
	}
}

func TestParseContentRangeTotal(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		bad  bool
	}{
		{in: "bytes 0-0/12345", want: 12345},
		{in: "bytes 0-999/999", want: 999},
		{in: "bytes */777", want: 777}, // unsized RANGE, usable total
		{in: "bytes 0-0/0", bad: true}, // zero total
		{in: "bytes 0-0/-5", bad: true},
		{in: "no-slash", bad: true},
	}
	for _, c := range cases {
		got, err := parseContentRangeTotal(c.in)
		if c.bad {
			if err == nil {
				t.Fatalf("parse(%q) must fail, got %d", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Fatalf("parse(%q) = %d, %v; want %d", c.in, got, err, c.want)
		}
	}
}
