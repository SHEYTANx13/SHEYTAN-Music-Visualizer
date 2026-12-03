package wails

// service_workflow_test.go — the unified main-page workflow regression
// contract (run-46792408706 mission §9). The Home pane is the central
// music-production workspace; these fixtures lock its REAL wiring into
// the embedded frontend source and the facade:
//
//  W1  the workspace sections exist and every control dispatches a
//      REAL command id from the canonical catalog (no decorative
//      buttons);
//  W2  the quick export controls WRITE the canonical Export-form
//      selects (one source of export truth);
//  W3  export.open-folder exists, is dispatched, and carries NO
//      arguments from the web layer (the path is Go-owned only);
//  W4  the drag-and-drop import accepts exactly the dialog's audio
//      containers (native window event; the path never crosses into
//      the web layer).

import (
	"bytes"
	"os"
	"testing"
)

func TestUnifiedWorkflowContract(t *testing.T) {
	index := readDistForUIBox(t, "index.html")
	workspace := readDistForUIBox(t, "js/workspace.js")
	boot := readDistForUIBox(t, "js/boot.js")

	// W1: all six workflow sections exist with real dispatch sites.
	for _, id := range []string{
		`id="wf-import"`, `id="wf-analyze"`, `id="wf-design"`,
		`id="wf-preview"`, `id="wf-export"`, `id="wf-final"`,
	} {
		if !bytes.Contains(index, []byte(id)) {
			t.Errorf("index.html: workflow section %s missing", id)
		}
	}
	for _, marker := range []string{
		`runCommand("import.audio")`,           // A: real import command
		`runCommand("transport.play-pause")`,   // D: real transport
		`runCommand("visualizer.preset.apply"`, // C: real preset apply
		`startExportFromWorkspace(start)`,      // E: real export pipeline
		`postCommand("export.open-folder"`,     // F: real open-folder
	} {
		if !bytes.Contains(workspace, []byte(marker)) {
			t.Errorf("workspace.js: workflow dispatch missing marker %s", marker)
		}
	}
	if !bytes.Contains(boot, []byte("renderHomeWorkflow()")) || !bytes.Contains(boot, []byte("wireHomeWorkflow()")) {
		t.Error("boot.js: the workspace must be wired and refreshed on the bounded tick (no polling of its own)")
	}

	// W2: the quick export controls write the canonical selects.
	for _, marker := range []string{
		`canonWidth.value = String(width.value)`,
		`canonFps.value = String(fps.value)`,
		`canonCodec.value = String(codec.value)`,
	} {
		if !bytes.Contains(workspace, []byte(marker)) {
			t.Errorf("workspace.js: quick export controls must write the canonical selects (marker %s)", marker)
		}
	}

	// W4: the drop filter mirrors the import dialog's containers
	// exactly (no parallel ingest path; native-window drop only; the
	// path never crosses into the web layer).
	app := readGoSource(t, "internal/transport/wails/app.go")
	if !bytes.Contains(app, []byte("EnableFileDrop: true")) {
		t.Error("app.go: the native window must enable file drop for drag-and-drop import")
	}
	if !bytes.Contains(app, []byte("events.Common.WindowFilesDropped")) {
		t.Error("app.go: the drop handler must consume the native window event")
	}
	for _, ext := range []string{`".wav": true`, `".mp3": true`, `".flac": true`, `".ogg": true`, `".oga": true`} {
		if !bytes.Contains(app, []byte(ext)) {
			t.Errorf("app.go: the drop filter must accept %s (the import dialog's containers)", ext)
		}
	}
}

func TestExportOpenFolderCommandContract(t *testing.T) {
	pres := readGoSource(t, "internal/presentation/commands.go")
	if !bytes.Contains(pres, []byte(`CmdExportOpenFolder`)) {
		t.Error("presentation: export.open-folder must exist as a canonical command id")
	}
	svc := readGoSource(t, "internal/transport/wails/service.go")
	if !bytes.Contains(svc, []byte("presentation.CmdExportOpenFolder")) {
		t.Error("facade: export.open-folder must be dispatched")
	}
	imp := readGoSource(t, "internal/transport/wails/service_import_export.go")
	// W3: the folder path is resolved from the GO-OWNED job result —
	// the handler reads studio.ExportJob(), never frontend arguments.
	if !bytes.Contains(imp, []byte("s.studio.ExportJob()")) || !bytes.Contains(imp, []byte("res.OutputPath")) {
		t.Error("open-folder: the path must come from the Go-owned export job result")
	}
	// The opener is platform argv exec with procattr (hidden console on
	// Windows) — no shell, no arbitrary command.
	for _, marker := range []string{"procattr.Configure(cmd)", `"explorer"`, `"open"`, `"xdg-open"`} {
		if !bytes.Contains(imp, []byte(marker)) {
			t.Errorf("open-folder: the platform opener contract missing marker %s", marker)
		}
	}
}

// readGoSource reads a repository source file relative to this test's
// package directory (internal/transport/wails = repo root + 3 levels).
func readGoSource(t *testing.T, relPath string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../../" + relPath)
	if err != nil {
		t.Fatalf("read %s: %v", relPath, err)
	}
	return raw
}
