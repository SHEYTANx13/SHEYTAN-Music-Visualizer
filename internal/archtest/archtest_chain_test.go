package archtest

// archtest_chain_test.go — the Stage-2 data-flow chain gate (run
// 50245688224): audio -> dsp -> songdna -> timeline -> modulation ->
// render/visualizer -> export must stay acyclic. In dependency terms
// a stage may import UPSTREAM (earlier) stages freely (that is the
// data-flow direction: consumers depend on producers); it must never
// import a DOWNSTREAM (later) stage, which would invert the pipeline,
// and same-stage edges are allowed only through the documented
// exception table. Together with the transport-import ban
// (TestCoreDoesNotImportWailsTransport) this keeps the core DAG
// honest.

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// dataFlowStages is the canonical data-flow order of the analysis ->
// render -> export pipeline. Packages inside one stage are siblings
// (the GPU renderer and the CPU visualizer share stage 5 by design:
// one modulation truth, two execution backends).
var dataFlowStages = [][]string{
	{"internal/audio"},                         // 0: decode + PCM
	{"internal/dsp"},                           // 1: analysis layers
	{"internal/songdna"},                       // 2: Song DNA profiles
	{"internal/timeline"},                      // 3: immutable seek timeline
	{"internal/modulation"},                    // 4: conditioner matrix + uniforms
	{"internal/render", "internal/visualizer"}, // 5: execution backends
	{"internal/export"},                        // 6: MP4 export terminal stage
}

// sanctionedForwardEdges are the ONLY allowed imports of a later-stage
// chain package, each with its documented reason:
//   - audio -> dsp: the decoder runs DSP primitives on its own PCM
//     during import (fingerprinting) before the analysis document
//     exists; dsp imports nothing internal, so no cycle is possible.
var sanctionedForwardEdges = map[string]string{
	"internal/audio|internal/dsp": "decode-side analysis: audio calls dsp on its own PCM (dsp imports nothing internal)",
}

// sanctionedSameStageEdges are the ONLY allowed imports within a stage:
var sanctionedSameStageEdges = map[string]string{
	"internal/render|internal/visualizer": "render composes the CPU visualizer's 2D modes for parity",
}

var importRe = regexp.MustCompile(`"github\.com/SHEYTANx13/SHEYTAN-Music-Visualizer/(internal/[a-z]+)"`)

func TestCoreDataFlowChain(t *testing.T) {
	root := repoRoot(t)
	stageOf := map[string]int{}
	for i, stage := range dataFlowStages {
		for _, pkg := range stage {
			stageOf[pkg] = i
		}
	}
	var offenders []string
	for _, stage := range dataFlowStages {
		for _, pkg := range stage {
			pkgPath := filepath.Join(root, filepath.FromSlash(pkg))
			if _, err := os.Stat(pkgPath); err != nil {
				continue // stage not present in this tree shape
			}
			walk(t, pkgPath, map[string]bool{".go": true}, func(rel string) {
				if strings.HasSuffix(rel, "_test.go") {
					return // tests may import anything; the gate is for prod code
				}
				data, err := os.ReadFile(filepath.Join(pkgPath, rel))
				if err != nil {
					return
				}
				for _, m := range importRe.FindAllStringSubmatch(string(data), -1) {
					target := m[1]
					if target == pkg {
						continue
					}
					q, isChain := stageOf[target]
					if !isChain {
						continue // non-chain internal deps are the DAG's leaves
					}
					p := stageOf[pkg]
					edge := pkg + "|" + target
					switch {
					case q < p:
						// upstream consumer edge: the data-flow direction.
					case q == p:
						if _, ok := sanctionedSameStageEdges[edge]; !ok {
							offenders = append(offenders,
								pkg+" -> "+target+" (same stage, undocumented same-stage edge)")
						}
					default: // q > p: downstream import inverts the pipeline
						if _, ok := sanctionedForwardEdges[edge]; !ok {
							offenders = append(offenders,
								pkg+" -> "+target+" (imports a LATER data-flow stage: pipeline inversion)")
						}
					}
				}
			})
		}
	}
	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("data-flow chain violations (audio -> dsp -> songdna -> timeline -> modulation -> render/visualizer -> export):\n%s",
			strings.Join(offenders, "\n"))
	}
}
