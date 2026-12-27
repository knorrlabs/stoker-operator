package syncengine

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// syncForDrift writes files to a source directory, syncs them to a fresh live
// directory with the given mapping destination, and returns the live directory
// and the sync's baseline.
func syncForDrift(t *testing.T, dest string, files map[string]string, normalize NormalizeFunc) (string, *Baseline) {
	t.Helper()
	src, live := t.TempDir(), t.TempDir()
	for rel, content := range files {
		writeDriftFile(t, src, rel, content)
	}
	result, err := (&Engine{}).ExecutePlan(&SyncPlan{
		Mappings:   []ResolvedMapping{{Source: src, Destination: dest, Type: "dir"}},
		StagingDir: filepath.Join(live, ".sync-staging"),
		LiveDir:    live,
		Normalize:  normalize,
	})
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}
	if result.Baseline == nil {
		t.Fatal("a live sync must return a baseline")
	}
	return live, result.Baseline
}

func writeDriftFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func checkDrift(t *testing.T, b *Baseline, ignore, addedDirs []string) *Drift {
	t.Helper()
	d, err := b.Check(ignore, addedDirs)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return d
}

func assertDrift(t *testing.T, got *Drift, want Drift) {
	t.Helper()
	if !reflect.DeepEqual(*got, want) {
		t.Errorf("drift = %+v, want %+v", *got, want)
	}
}

func TestBaselineCheck(t *testing.T) {
	live, b := syncForDrift(t, "projects", map[string]string{
		"a/project.json": "1",
		"a/view.json":    "2",
		"a/gone.json":    "3",
	}, nil)
	assertDrift(t, checkDrift(t, b, nil, []string{"projects/a"}), Drift{})

	writeDriftFile(t, live, "projects/a/view.json", "edited")
	if err := os.Remove(filepath.Join(live, "projects/a/gone.json")); err != nil {
		t.Fatal(err)
	}
	writeDriftFile(t, live, "projects/a/new.json", "added by hand")
	writeDriftFile(t, live, "projects/a/.resources/x", "protected")
	writeDriftFile(t, live, "projects/other/project.json", "not a watched directory")

	want := Drift{
		Modified: []string{"projects/a/view.json"},
		Missing:  []string{"projects/a/gone.json"},
		Added:    []string{"projects/a/new.json"},
	}
	// Twice, because the second check uses the recorded file state.
	assertDrift(t, checkDrift(t, b, nil, []string{"projects/a"}), want)
	assertDrift(t, checkDrift(t, b, nil, []string{"projects/a"}), want)

	assertDrift(t, checkDrift(t, b, []string{"**/view.json", "**/gone.json", "**/new.json"}, []string{"projects/a"}), Drift{})
	assertDrift(t, checkDrift(t, b, []string{"**"}, []string{"projects/a"}), Drift{})

	// Putting the files back clears it.
	writeDriftFile(t, live, "projects/a/view.json", "2")
	writeDriftFile(t, live, "projects/a/gone.json", "3")
	if err := os.Remove(filepath.Join(live, "projects/a/new.json")); err != nil {
		t.Fatal(err)
	}
	assertDrift(t, checkDrift(t, b, nil, []string{"projects/a"}), Drift{})
}

func TestBaselineCheckSeesSameSizeEditAfterCleanCheck(t *testing.T) {
	live, b := syncForDrift(t, "config", map[string]string{"a.json": "1"}, nil)
	assertDrift(t, checkDrift(t, b, nil, nil), Drift{})

	p := filepath.Join(live, "config/a.json")
	writeDriftFile(t, live, "config/a.json", "2")
	later := time.Now().Add(time.Second) // filesystems may round timestamps
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	assertDrift(t, checkDrift(t, b, nil, nil), Drift{Modified: []string{"config/a.json"}})
}

func TestBaselineCheckReplacedBySymlink(t *testing.T) {
	live, b := syncForDrift(t, "config", map[string]string{"a.json": "1"}, nil)
	p := filepath.Join(live, "config/a.json")
	writeDriftFile(t, live, "elsewhere.json", "1")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(live, "elsewhere.json"), p); err != nil {
		t.Fatal(err)
	}
	assertDrift(t, checkDrift(t, b, nil, nil), Drift{Modified: []string{"config/a.json"}})
}

func TestBaselineCheckAddedNeedsManagedRoot(t *testing.T) {
	// The mapping covers one directory of the project, so files elsewhere in
	// the project are not Stoker's to judge.
	live, b := syncForDrift(t, "projects/a/views", map[string]string{"v.json": "1"}, nil)
	writeDriftFile(t, live, "projects/a/scripts/s.py", "x")
	writeDriftFile(t, live, "projects/a/views/w.json", "x")
	assertDrift(t, checkDrift(t, b, nil, []string{"projects/a"}), Drift{Added: []string{"projects/a/views/w.json"}})
}

func TestBaselineCheckNormalizes(t *testing.T) {
	upper := func(_ string, data []byte) []byte { return bytes.ToUpper(data) }
	live, b := syncForDrift(t, "config", map[string]string{"a.txt": "abc"}, upper)

	writeDriftFile(t, live, "config/a.txt", "ABC")
	assertDrift(t, checkDrift(t, b, nil, nil), Drift{})
	writeDriftFile(t, live, "config/a.txt", "ABD")
	assertDrift(t, checkDrift(t, b, nil, nil), Drift{Modified: []string{"config/a.txt"}})
}

func TestDryRunHasNoBaseline(t *testing.T) {
	src, live := t.TempDir(), t.TempDir()
	writeDriftFile(t, src, "a.json", "1")
	result, err := (&Engine{}).ExecutePlan(&SyncPlan{
		Mappings:   []ResolvedMapping{{Source: src, Destination: "config", Type: "dir"}},
		StagingDir: filepath.Join(live, ".sync-staging"),
		LiveDir:    live,
		DryRun:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Baseline != nil {
		t.Error("a dry run writes nothing, so it must not return a baseline")
	}
}
