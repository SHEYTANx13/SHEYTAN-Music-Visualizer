package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAuditCleanCurrentTree audits the repository's real
// build-windows.ps1 when the test runs inside the repo checkout.
func TestAuditCleanCurrentTree(t *testing.T) {
	cand := filepath.Join("..", "..", "..", "scripts", "build", "build-windows.ps1")
	data, err := os.ReadFile(cand)
	if err != nil {
		t.Skipf("build-windows.ps1 not found from this checkout location: %v", err)
	}
	if problems := audit(string(data)); len(problems) > 0 {
		t.Errorf("parent-only variable references found: %v", problems)
	}
}

const sampleHeader = `$rc = Capture-Step -Job $job -Step "sample-gate" -ToolContext "gate:x" -Command {
`

func TestAuditDetectsParentOnlyReference(t *testing.T) {
	src := sampleHeader + `    $rc = $shellOk
}
if ($rc -eq 0) { Write-Output "shell resource gate: OK" } else { Fail-Gate "build-shell-resource" }
`
	problems := audit(src)
	if len(problems) == 0 {
		t.Fatal("mutant with parent-only $shellOk was NOT detected")
	}
	if problems[0][0] != "sample-gate" || problems[0][1] != "shellOk" {
		t.Errorf("problems = %v", problems)
	}
}

func TestAuditAllowsAssignedAndAutomatic(t *testing.T) {
	src := sampleHeader + `    # comment mentioning $parentOnly must NOT count
    $local = $env:SHEYAN_X
    $list = @("a", "b")
    foreach ($item in $list) { $local = $item }
    $counter++
    $ok = ($local == $null) -and $true -and $_ -ne $false
    if ($LASTEXITCODE -ne 0) { $ok = $false }
}
`
	if problems := audit(src); len(problems) > 0 {
		t.Errorf("clean body flagged: %v", problems)
	}
}

func TestAuditGoTagsAndRepoRootPreambles(t *testing.T) {
	goTagsSrc := `$rc = Capture-Step -Job $job -Step "go-test" -ToolContext "gate:go-test" -GoTags -Command {
    go test $goTags ./...
}
`
	if problems := audit(goTagsSrc); len(problems) > 0 {
		t.Errorf("-GoTags body flagged: %v", problems)
	}
	repoRootSrc := `$rc = Capture-Step -Job $job -Step "stage-portable" -ToolContext "gate:stage" -RequireRepoRoot -Command {
    . (Join-Path $repoRoot "scripts/ci/Resolve-RepoRoot.ps1")
}
`
	if problems := audit(repoRootSrc); len(problems) > 0 {
		t.Errorf("-RequireRepoRoot body flagged: %v", problems)
	}
	// Without the switch, the same reference MUST be flagged.
	bare := `$rc = Capture-Step -Job $job -Step "stage-portable" -ToolContext "gate:stage" -Command {
    . (Join-Path $repoRoot "scripts/ci/Resolve-RepoRoot.ps1")
}
`
	problems := audit(bare)
	if len(problems) == 0 {
		t.Fatal("repoRoot without -RequireRepoRoot must be flagged")
	}
	if !strings.Contains(problems[0][1], "repoRoot") {
		t.Errorf("problems = %v", problems)
	}
}

func TestExtractBlocksSkipsComments(t *testing.T) {
	src := sampleHeader + `    # the retired $shellOk variable is only prose here
    Write-Output "done"
}
`
	if problems := audit(src); len(problems) > 0 {
		t.Errorf("comment-only mention flagged: %v", problems)
	}
}

func TestAuditParamVariables(t *testing.T) {
	src := sampleHeader + `    param($custom)
    Write-Output $custom
}
`
	if problems := audit(src); len(problems) > 0 {
		t.Errorf("param variable flagged: %v", problems)
	}
}
