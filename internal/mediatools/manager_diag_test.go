package mediatools

// manager_diag_test.go - run 47535895936 (LOG-57) regression
// fixtures: the update check must emit exactly ONE bounded structured
// diagnostic record per check (size-resolved / size-unknown /
// ready-no-download-needed) through the manager's logger, so a failed
// dependency probe is investigatable from the central diagnostic
// record instead of being silent.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// diagCapture is a thread-safe slog handler that records every record
// it is given; the fixtures install it as the process-default logger
// for the duration of one check (the manager falls back to
// slog.Default(), which is exactly the channel the app wires to its
// central runtime log).
type diagCapture struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *diagCapture) Enabled(context.Context, slog.Level) bool { return true }

func (h *diagCapture) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r)
	return nil
}

func (h *diagCapture) WithAttrs(attrs []slog.Attr) slog.Handler { return h }

func (h *diagCapture) WithGroup(name string) slog.Handler { return h }

func (h *diagCapture) snapshot() []slog.Record {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]slog.Record(nil), h.records...)
}

// captureDiagnostics installs the capture handler as the process
// default for one test and restores the previous default afterwards.
func captureDiagnostics(t *testing.T) *diagCapture {
	t.Helper()
	cap := &diagCapture{}
	old := slog.Default()
	slog.SetDefault(slog.New(cap))
	t.Cleanup(func() { slog.SetDefault(old) })
	return cap
}

// attr returns the record's attribute value for a key ("" when the
// key is absent - slog.Attr zero values stay distinguishable from
// present-but-empty only by Key, which is what the fixtures assert).
func attr(r slog.Record, key string) string {
	var out string
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			out = a.Value.String()
			return false
		}
		return true
	})
	return out
}

func TestUpdateCheckLogsSizeResolved(t *testing.T) {
	cap := captureDiagnostics(t)
	m := assetManager(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "321098")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if _, err := m.CheckForUpdate(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	recs := cap.snapshot()
	if len(recs) != 1 {
		t.Fatalf("the check must emit exactly ONE record, got %d", len(recs))
	}
	r := recs[0]
	if r.Level != slog.LevelInfo {
		t.Fatalf("resolved probe must log Info, got %v", r.Level)
	}
	if attr(r, "component") != "mediatools" || attr(r, "operation") != "update-check" {
		t.Fatalf("record must carry component/operation, got %q/%q", attr(r, "component"), attr(r, "operation"))
	}
	if attr(r, "outcome") != "size-resolved" {
		t.Fatalf("outcome = %q, want size-resolved", attr(r, "outcome"))
	}
	if attr(r, "assetBytes") != "321098" {
		t.Fatalf("assetBytes = %q, want 321098", attr(r, "assetBytes"))
	}
}

func TestUpdateCheckLogsSizeUnknown(t *testing.T) {
	cap := captureDiagnostics(t)
	m := assetManager(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent) // nothing usable
	})
	if _, err := m.CheckForUpdate(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	recs := cap.snapshot()
	if len(recs) != 1 {
		t.Fatalf("the check must emit exactly ONE record, got %d", len(recs))
	}
	r := recs[0]
	if r.Level != slog.LevelWarn {
		t.Fatalf("unknown probe must log Warn, got %v", r.Level)
	}
	if attr(r, "outcome") != "size-unknown" {
		t.Fatalf("outcome = %q, want size-unknown", attr(r, "outcome"))
	}
	if attr(r, "reason") == "" {
		t.Fatal("the unknown outcome must carry an actionable reason")
	}
}

// A ready installation logs its own bounded outcome and never probes
// the asset (the probe-count half of the contract is already pinned by
// TestCheckForUpdateReadyNeedsNoSize; this fixture pins the log half).
func TestUpdateCheckLogsReady(t *testing.T) {
	cap := captureDiagnostics(t)
	pinTestPlatform(t)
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
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "999999")
			w.WriteHeader(http.StatusOK) // would be usable - it must NOT be probed
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archive)
	}))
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
	if err := m.Install(context.Background()); err != nil {
		t.Fatalf("install: %v", err)
	}
	cap.mu.Lock()
	cap.records = nil
	cap.mu.Unlock()
	if _, err := m.CheckForUpdate(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	recs := cap.snapshot()
	if len(recs) != 1 {
		t.Fatalf("the ready check must emit exactly ONE record, got %d", len(recs))
	}
	if recs[0].Level != slog.LevelInfo {
		t.Fatalf("ready check must log Info, got %v", recs[0].Level)
	}
	if attr(recs[0], "outcome") != "ready-no-download-needed" {
		t.Fatalf("outcome = %q, want ready-no-download-needed", attr(recs[0], "outcome"))
	}
}
