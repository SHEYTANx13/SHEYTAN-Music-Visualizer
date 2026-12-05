package presentation

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestDestinationCatalogComplete(t *testing.T) {
	cat := DestinationCatalog()
	if len(cat) != 11 {
		t.Fatalf("catalog has %d destinations, want 11", len(cat))
	}
	for i, d := range cat {
		if d.Order != i+1 {
			t.Errorf("destination %s order %d, want %d", d.ID, d.Order, i+1)
		}
		if err := ValidateDestination(d.ID); err != nil {
			t.Errorf("destination %s invalid: %v", d.ID, err)
		}
	}
}

// Run 46404135604: growing the destination catalog must never reset a
// persisted layout. ReconcileDestinationOrder keeps the user's relative
// order, inserts missing canonical destinations at their canonical
// position, drops unknown ids and dedupes — always producing a valid
// permutation.
// RUN 46433482212 (owner blueprint 30 Nov 2026 §05): the mesh surface is
// a disabled SOON destination — the catalog must keep exactly one
// unavailable entry, carrying an honest empty state, while every other
// destination stays available. The reconcile keeps the mesh slot (the
// destination remains canonical), so persisted layouts keep their shape.
func TestMeshDestinationIsDisabledSoon(t *testing.T) {
	catalog := DestinationCatalog()
	if len(catalog) != len(Destinations) {
		t.Fatalf("catalog has %d entries, want %d", len(catalog), len(Destinations))
	}
	unavailable := 0
	var mesh *DestinationInfo
	for i := range catalog {
		if catalog[i].Available {
			continue
		}
		unavailable++
		if catalog[i].ID == DestMesh {
			mesh = &catalog[i]
		}
	}
	if unavailable != 1 || mesh == nil {
		t.Fatalf("exactly one unavailable destination (mesh) expected, got %d unavailable (mesh found: %v)", unavailable, mesh != nil)
	}
	if strings.TrimSpace(mesh.EmptyState) == "" {
		t.Fatalf("the disabled mesh destination must carry a non-empty honest empty state")
	}
	if !strings.Contains(mesh.EmptyState, "coming soon") {
		t.Fatalf("mesh empty state must state the honest SOON condition, got %q", mesh.EmptyState)
	}
	for _, info := range catalog {
		if info.ID != DestMesh && !info.Available {
			t.Fatalf("destination %s must stay available; only mesh is the SOON placeholder", info.ID)
		}
	}
}

// Run 47455975180: the legacy set below predates the Requirements and
// System Files retirement. The reconcile must drop the retired ids
// (unknown to the canonical set), keep every other relative order, and
// insert mesh at its canonical position — a tab removal must not reset
// a user's persisted layout any more than catalog growth did.
func TestReconcileDestinationOrderLegacySet(t *testing.T) {
	legacy := []Destination{
		DestHome, DestStudio, DestWorlds, DestTemplates, DestLibrary,
		DestSongDNA, DestExport, DestRequirements, DestDownloads,
		DestSystemFiles, DestSettings, DestDiagnostics,
	}
	got := ReconcileDestinationOrder(legacy)
	if err := ValidateDestinationOrder(got); err != nil {
		t.Fatalf("reconciled order invalid: %v (%+v)", err, got)
	}
	if len(got) != len(Destinations) {
		t.Fatalf("reconciled order has %d entries, want %d", len(got), len(Destinations))
	}
	// mesh lands at its canonical position (after worlds); every other
	// destination keeps the user's relative order.
	if got[3] != DestMesh {
		t.Fatalf("mesh must be inserted at canonical position 3, got %+v", got)
	}
	want := []Destination{
		DestHome, DestStudio, DestWorlds, DestMesh, DestTemplates,
		DestLibrary, DestSongDNA, DestExport, DestDownloads,
		DestSettings, DestDiagnostics,
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("position %d: got %s want %s", i, got[i], want[i])
		}
	}
}

// Run 47455975180 regression: the retired destinations must never
// reappear in the canonical set or the shell catalog.
func TestRetiredDestinationsAreGone(t *testing.T) {
	for _, d := range Destinations {
		if d == DestRequirements || d == DestSystemFiles {
			t.Fatalf("retired destination %s must not be canonical", d)
		}
	}
	for _, info := range DestinationCatalog() {
		if info.ID == DestRequirements || info.ID == DestSystemFiles {
			t.Fatalf("retired destination %s must not be in the shell catalog", info.ID)
		}
	}
	if err := ValidateDestination(DestRequirements); err == nil {
		t.Fatal("retired destination must fail validation (unknown id)")
	}
	if err := ValidateDestination(DestSystemFiles); err == nil {
		t.Fatal("retired destination must fail validation (unknown id)")
	}
}

func TestReconcileDestinationOrderKeepsUserReorder(t *testing.T) {
	// A user reordered export BEFORE library in an older build; the
	// reconcile must keep that preference, not canonicalize it.
	persisted := []Destination{
		DestHome, DestExport, DestLibrary, DestSettings, "bogus", DestHome,
	}
	got := ReconcileDestinationOrder(persisted)
	if err := ValidateDestinationOrder(got); err != nil {
		t.Fatalf("reconciled order invalid: %v (%+v)", err, got)
	}
	idx := map[Destination]int{}
	for i, d := range got {
		idx[d] = i
	}
	if idx[DestExport] > idx[DestLibrary] {
		t.Fatalf("user's export-before-library preference must survive: %+v", got)
	}
	// home/export/library/settings keep their EXACT relative order;
	// everything else fills the canonical-consistent gaps.
	idx = map[Destination]int{}
	for i, d := range got {
		idx[d] = i
	}
	if !(idx[DestHome] < idx[DestExport] && idx[DestExport] < idx[DestLibrary] && idx[DestLibrary] < idx[DestSettings]) {
		t.Fatalf("persisted relative order broken: %+v", got)
	}
}

func TestReconcileDestinationOrderEmptyAndUnknown(t *testing.T) {
	got := ReconcileDestinationOrder(nil)
	if err := ValidateDestinationOrder(got); err != nil {
		t.Fatalf("nil order must reconcile to the canonical set: %v", err)
	}
	got = ReconcileDestinationOrder([]Destination{"bogus", "also-bogus"})
	if err := ValidateDestinationOrder(got); err != nil {
		t.Fatalf("all-unknown order must reconcile to the canonical set: %v", err)
	}
}

func TestValidateDestinationOrderRejectsBadPermutations(t *testing.T) {
	if err := ValidateDestinationOrder([]Destination{DestHome}); err == nil {
		t.Fatal("short order accepted")
	}
	dup := append([]Destination{}, Destinations...)
	dup[3] = DestHome
	if err := ValidateDestinationOrder(dup); err == nil {
		t.Fatal("duplicate order accepted")
	}
	if err := ValidateDestinationOrder(append([]Destination{}, Destinations...)); err != nil {
		t.Fatalf("canonical order rejected: %v", err)
	}
}

func TestCommandIDsStable(t *testing.T) {
	for _, c := range []CommandID{CmdImportAudio, CmdPlayPause, CmdExportStart, CmdNavigate, CmdQuit} {
		if err := ValidateCommand(c); err != nil {
			t.Errorf("command %s invalid: %v", c, err)
		}
	}
	if err := ValidateCommand("bogus.command"); err == nil {
		t.Fatal("unknown command accepted")
	}
}

func TestEventBusCoalescesHighFrequencyKinds(t *testing.T) {
	bus := NewEventBus(16)
	for i := 0; i < 1000; i++ {
		bus.Publish(EvTransportClock, 7, TransportDTO{Session: 7})
	}
	envs, _ := bus.Drain()
	if len(envs) != 1 {
		t.Fatalf("coalesced clock produced %d envelopes, want 1", len(envs))
	}
	if envs[0].Generation != 7 {
		t.Fatalf("envelope generation %d, want 7", envs[0].Generation)
	}
}

func TestEventBusDiscreteBoundedDropOldest(t *testing.T) {
	bus := NewEventBus(16)
	for i := 0; i < 100; i++ {
		bus.Publish(EvLibraryChanged, 1, i)
	}
	envs, dropped := bus.Drain()
	if len(envs) != 16 {
		t.Fatalf("discrete queue length %d, want 16 (bounded)", len(envs))
	}
	if dropped.Count == 0 {
		t.Fatal("overflow not accounted")
	}
	// Order must be preserved with drop-oldest: last event is the newest.
	last := envs[len(envs)-1].Payload.(int)
	if last != 99 {
		t.Fatalf("newest discrete event lost: got %d", last)
	}
}

func TestEventBusGenerationResetClearsPending(t *testing.T) {
	bus := NewEventBus(16)
	bus.Publish(EvTransportState, 1, "stale")
	bus.SetGeneration(2)
	bus.Publish(EvTransportState, 2, "fresh")
	envs, _ := bus.Drain()
	if len(envs) != 1 || envs[0].Payload.(string) != "fresh" {
		t.Fatalf("stale envelope survived generation reset: %+v", envs)
	}
}

func TestEventBusConcurrentPublishNoLostUpdate(t *testing.T) {
	bus := NewEventBus(256)
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				bus.Publish(EvDiagnostics, 1, i)
			}
		}()
	}
	wg.Wait()
	envs, _ := bus.Drain()
	total := len(envs)
	if total != 256 { // bounded queue, drop-oldest, exact capacity
		t.Fatalf("queue holds %d, want 256", total)
	}
}

func TestDTORoundTrip(t *testing.T) {
	lay := DefaultLayout()
	b, err := json.Marshal(lay)
	if err != nil {
		t.Fatalf("marshal layout: %v", err)
	}
	var back WorkspaceLayoutDTO
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("unmarshal layout: %v", err)
	}
	if back.Version != DTOVersion || len(back.TabOrder) != 11 {
		t.Fatalf("layout round trip broken: %+v", back)
	}
}

func TestLayoutStoreRoundTripAndRecovery(t *testing.T) {
	path := t.TempDir() + "/nested/workspace-layout.json"
	store := NewLayoutStore(path)
	lay, err := store.Load()
	if err != nil || lay.ActiveTab != DestHome {
		t.Fatalf("first load: lay=%+v err=%v", lay, err)
	}
	lay.ActiveTab = DestStudio
	if err := store.Save(lay); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := store.Load()
	if err != nil || got.ActiveTab != DestStudio {
		t.Fatalf("reload: lay=%+v err=%v", got, err)
	}
	// Corrupt state recovers to default with ErrRecovered.
	if err := writeFile(path, []byte("{corrupt json")); err != nil {
		t.Fatal(err)
	}
	rec, err := store.Load()
	if rec.ActiveTab != DestHome {
		t.Fatalf("corrupt recovery returned %+v", rec)
	}
	if err == nil || err != ErrRecovered {
		t.Fatalf("corrupt recovery err=%v, want ErrRecovered", err)
	}
	// v0 migration (fixture updated for the thirteen-destination set:
	// songdna is a first-class destination since repair/run-46033044814;
	// mesh since run 46404135604). The LEGACY twelve-destination v0 file
	// below still migrates successfully: ReconcileDestinationOrder keeps
	// the user's relative order and inserts mesh at its canonical
	// position (run 46404135604 repair — catalog growth no longer resets
	// persisted layouts).
	if err := writeFile(path, []byte(`{"order":["home","studio","worlds","templates","library","songdna","export","requirements","downloads","system-files","settings","diagnostics"]}`)); err != nil {
		t.Fatal(err)
	}
	mig, err := store.Load()
	if err != nil {
		t.Fatalf("v0 migration err=%v", err)
	}
	if mig.Version != 1 || mig.TabOrder[0] != DestHome {
		t.Fatalf("v0 migration result %+v", mig)
	}
	if len(mig.TabOrder) != 11 || mig.TabOrder[3] != DestMesh {
		t.Fatalf("legacy v0 order must reconcile to the eleven-destination set with mesh at its canonical position and the retired ids dropped: %+v", mig.TabOrder)
	}
	for _, d := range mig.TabOrder {
		if d == DestRequirements || d == DestSystemFiles {
			t.Fatalf("retired destination survived migration: %+v", mig.TabOrder)
		}
	}
}

func writeFile(path string, b []byte) error {
	return osWriteFile(path, b)
}

func osWriteFile(path string, b []byte) error {
	return os.WriteFile(path, b, 0o644)
}
