package syncengine

import (
	"os"
	"path/filepath"
	"testing"
)

// Files the gateway writes at runtime inside a managed root must survive every
// sync, because no sync wrote them (#300).
func TestExecutePlan_ManifestCleanup_KeepsRuntimeFiles(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	live := filepath.Join(tmp, "live")
	writeTestFile(t, filepath.Join(src, "resources", "core", "a.json"), "a")
	writeTestFile(t, filepath.Join(src, "resources", "core", "b.json"), "b")
	writeTestFile(t, filepath.Join(live, "config", "local", "runtime.json"), "rt")
	writeTestFile(t, filepath.Join(live, "config", "resources", "local", "state.json"), "st")

	plan := func(dryRun bool) *SyncPlan {
		return &SyncPlan{
			Mappings:   []ResolvedMapping{{Source: src, Destination: "config/", Type: "dir"}},
			StagingDir: filepath.Join(tmp, "staging"),
			LiveDir:    live,
			DryRun:     dryRun,
		}
	}
	engine := &Engine{}

	// First sync: no manifest yet, so nothing is deleted.
	res, err := engine.ExecutePlan(plan(false))
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesDeleted != 0 {
		t.Fatalf("first sync deleted %d files, want 0", res.FilesDeleted)
	}
	if _, err := os.Stat(filepath.Join(live, ManifestFileName)); err != nil {
		t.Fatalf("manifest not written: %v", err)
	}

	// Remove b.json from Git.
	if err := os.Remove(filepath.Join(src, "resources", "core", "b.json")); err != nil {
		t.Fatal(err)
	}

	// Dry run reports exactly b.json.
	res, err = engine.ExecutePlan(plan(true))
	if err != nil {
		t.Fatal(err)
	}
	if got := res.DryRunDiff.Deleted; len(got) != 1 || got[0] != "config/resources/core/b.json" {
		t.Fatalf("dry-run deleted = %v, want [config/resources/core/b.json]", got)
	}

	res, err = engine.ExecutePlan(plan(false))
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesDeleted != 1 {
		t.Fatalf("deleted %d files, want 1", res.FilesDeleted)
	}
	if _, err := os.Stat(filepath.Join(live, "config", "resources", "core", "b.json")); !os.IsNotExist(err) {
		t.Error("b.json should have been deleted")
	}
	for _, keep := range []string{
		"config/resources/core/a.json",
		"config/local/runtime.json",
		"config/resources/local/state.json",
	} {
		if _, err := os.Stat(filepath.Join(live, keep)); err != nil {
			t.Errorf("%s should have been kept: %v", keep, err)
		}
	}

	// b.json is gone from the manifest, so a file the gateway later writes
	// at that path is left alone.
	writeTestFile(t, filepath.Join(live, "config", "resources", "core", "b.json"), "gw")
	res, err = engine.ExecutePlan(plan(false))
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesDeleted != 0 {
		t.Errorf("deleted %d files, want 0", res.FilesDeleted)
	}
}

func TestExecutePlan_ManifestCleanup_CorruptManifestDeletesNothing(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	live := filepath.Join(tmp, "live")
	writeTestFile(t, filepath.Join(src, "keep.json"), "k")
	writeTestFile(t, filepath.Join(live, "config", "orphan.json"), "o")
	writeTestFile(t, filepath.Join(live, ManifestFileName), "{not json")

	res, err := (&Engine{}).ExecutePlan(&SyncPlan{
		Mappings:   []ResolvedMapping{{Source: src, Destination: "config", Type: "dir"}},
		StagingDir: filepath.Join(tmp, "staging"),
		LiveDir:    live,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesDeleted != 0 {
		t.Errorf("deleted %d files, want 0", res.FilesDeleted)
	}
	if _, err := os.Stat(filepath.Join(live, "config", "orphan.json")); err != nil {
		t.Error("orphan.json should have been kept")
	}
}

func TestExecutePlan_ManifestCleanup_IgnoresEscapesAndSymlinks(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	live := filepath.Join(tmp, "live")
	outside := filepath.Join(tmp, "outside")
	writeTestFile(t, filepath.Join(src, "keep.json"), "k")
	writeTestFile(t, filepath.Join(outside, "secret.json"), "s")
	if err := os.MkdirAll(filepath.Join(live, "config"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(live, "config", "link")); err != nil {
		t.Fatal(err)
	}
	writePriorManifest(t, live, "../outside/secret.json", "config/link/secret.json")

	res, err := (&Engine{}).ExecutePlan(&SyncPlan{
		Mappings:   []ResolvedMapping{{Source: src, Destination: "config", Type: "dir"}},
		StagingDir: filepath.Join(tmp, "staging"),
		LiveDir:    live,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesDeleted != 0 {
		t.Errorf("deleted %d files, want 0", res.FilesDeleted)
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.json")); err != nil {
		t.Error("file outside the live dir must not be deleted")
	}
}
