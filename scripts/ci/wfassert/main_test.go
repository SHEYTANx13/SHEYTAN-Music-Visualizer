package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJobSliceAndUploads(t *testing.T) {
	wf := "jobs:\n" +
		"  build-windows:\n" +
		"    steps:\n" +
		"      - name: up\n" +
		"        uses: actions/upload-artifact@v\n" +
		"        with:\n" +
		"          name: windows-candidate-attempt1\n" +
		"          path: dist/SHEYTAN-Music-Visualizer-windows-x64.zip\n" +
		"          archive: false\n" +
		"  build-linux:\n" +
		"    steps:\n" +
		"      - run: echo hi\n"
	lines := strings.Split(wf, "\n")
	body := jobSlice(lines, "build-windows")
	if body == nil {
		t.Fatal("jobSlice found nothing")
	}
	if len(body) < 8 {
		t.Fatalf("slice too short: %d", len(body))
	}
	if jobSlice(lines, "nope") != nil {
		t.Error("missing job must return nil")
	}
	ups := uploadsIn(body)
	if len(ups) != 1 {
		t.Fatalf("uploads=%d", len(ups))
	}
	if ups[0].name != "windows-candidate-attempt1" || !strings.Contains(ups[0].path, "windows-x64.zip") || ups[0].archive != "false" {
		t.Errorf("upload parsed wrong: %+v", ups[0])
	}
	if len(uploadsIn(jobSlice(lines, "build-linux"))) != 0 {
		t.Error("linux job must have no uploads")
	}
}

func TestWriterSliceNames(t *testing.T) {
	src := "var (\n\trequiredCallerResults = []string{\n\t\t\"RESULT_WINDOWS\",\n\t}\n\trequiredCallerDownloads = []string{\n\t\t\"DOWNLOAD_WINDOWS\",\n\t}\n)\n"
	res := writerSliceNames(src)
	if len(res) != 2 || !contains(res, "RESULT_WINDOWS") || !contains(res, "DOWNLOAD_WINDOWS") {
		t.Errorf("writerSliceNames = %v", res)
	}
}

func TestManifestEnvParityOnRealWorkflow(t *testing.T) {
	wf := filepath.Join("..", "..", ".github", "workflows", "build.yml")
	wr := filepath.Join("..", "..", "scripts", "ci", "write-manifest", "main.go")
	if _, err := os.Stat(wf); err != nil {
		t.Skipf("workflow not reachable from checkout: %v", err)
	}
	var sink strings.Builder
	if rc := cmdManifestEnvParity(wf, wr, &sink); rc != 0 {
		t.Errorf("parity rc=%d out=%s", rc, sink.String())
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestDagStructureOnRealWorkflows(t *testing.T) {
	bd := filepath.Join("..", "..", ".github", "workflows", "build.yml")
	cq := filepath.Join("..", "..", ".github", "workflows", "codeql.yml")
	if _, err := os.Stat(bd); err != nil {
		t.Skipf("workflows not reachable from checkout: %v", err)
	}
	var sink strings.Builder
	if rc := cmdDagStructure(bd, cq, &sink); rc != 0 {
		t.Errorf("dag-structure rc=%d out=%s", rc, sink.String())
	}
	if !strings.Contains(sink.String(), "DAG-CHECKS-FAILED=0") {
		t.Errorf("expected zero failed DAG checks, out=%s", sink.String())
	}
}
