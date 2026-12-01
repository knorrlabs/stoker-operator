package syncengine

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestExecutePlan_OrderedOverlay(t *testing.T) {
	// Later mappings should overwrite files from earlier mappings.
	tmp := t.TempDir()

	// Create two source directories with overlapping files.
	srcBase := filepath.Join(tmp, "src-base")
	srcOverlay := filepath.Join(tmp, "src-overlay")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	writeTestFile(t, filepath.Join(srcBase, "config.json"), "base-content")
	writeTestFile(t, filepath.Join(srcBase, "shared.txt"), "shared")
	writeTestFile(t, filepath.Join(srcOverlay, "config.json"), "overlay-content")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: srcBase, Destination: "config", Type: "dir"},
			{Source: srcOverlay, Destination: "config", Type: "dir"},
		},
		StagingDir: staging,
		LiveDir:    live,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	// config.json should have overlay content (second mapping wins).
	got := readTestFile(t, filepath.Join(live, "config", "config.json"))
	if got != "overlay-content" {
		t.Errorf("expected overlay-content, got %q", got)
	}

	// shared.txt should still exist from base.
	got = readTestFile(t, filepath.Join(live, "config", "shared.txt"))
	if got != "shared" {
		t.Errorf("expected shared, got %q", got)
	}

	if result.FilesAdded != 2 {
		t.Errorf("expected 2 added, got %d", result.FilesAdded)
	}
}

func TestExecutePlan_FileMapping(t *testing.T) {
	tmp := t.TempDir()

	srcFile := filepath.Join(tmp, "src", "special.yaml")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	writeTestFile(t, srcFile, "file-content")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: srcFile, Destination: "deep/nested/special.yaml", Type: "file"},
		},
		StagingDir: staging,
		LiveDir:    live,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	got := readTestFile(t, filepath.Join(live, "deep", "nested", "special.yaml"))
	if got != "file-content" {
		t.Errorf("expected file-content, got %q", got)
	}

	if result.FilesAdded != 1 {
		t.Errorf("expected 1 added, got %d", result.FilesAdded)
	}
}

func TestExecutePlan_OrphanCleanup_ManagedOnly(t *testing.T) {
	tmp := t.TempDir()

	src := filepath.Join(tmp, "src")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	// Source has one file.
	writeTestFile(t, filepath.Join(src, "keep.txt"), "keep")

	// Live has an orphan in the managed dir and a file outside managed dirs.
	writeTestFile(t, filepath.Join(live, "config", "orphan.txt"), "orphan")
	writeTestFile(t, filepath.Join(live, "unmanaged", "safe.txt"), "safe")
	// A previous sync wrote both; only the one under a managed root is cleaned.
	writePriorManifest(t, live, "config/orphan.txt", "unmanaged/safe.txt")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: src, Destination: "config", Type: "dir"},
		},
		StagingDir: staging,
		LiveDir:    live,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	// Orphan in managed dir should be deleted.
	if _, err := os.Stat(filepath.Join(live, "config", "orphan.txt")); !os.IsNotExist(err) {
		t.Error("orphan.txt should have been deleted")
	}

	// File outside managed dirs should be preserved.
	got := readTestFile(t, filepath.Join(live, "unmanaged", "safe.txt"))
	if got != "safe" {
		t.Errorf("expected safe, got %q", got)
	}

	if result.FilesDeleted != 1 {
		t.Errorf("expected 1 deleted, got %d", result.FilesDeleted)
	}
}

// A destination written with a trailing slash ("config/", as in the quickstart)
// must clean orphans exactly like "config" (#300).
func TestExecutePlan_OrphanCleanup_TrailingSlashDestination(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("dryRun=%v", dryRun), func(t *testing.T) {
			tmp := t.TempDir()

			src := filepath.Join(tmp, "src")
			staging := filepath.Join(tmp, "staging")
			live := filepath.Join(tmp, "live")

			writeTestFile(t, filepath.Join(src, "core", "keep.json"), "keep")
			writeTestFile(t, filepath.Join(live, "config", "core", "keep.json"), "keep")
			writeTestFile(t, filepath.Join(live, "config", "core", "orphan.json"), "orphan")
			writeTestFile(t, filepath.Join(live, "unmanaged", "safe.txt"), "safe")
			writePriorManifest(t, live, "config/core/keep.json", "config/core/orphan.json")

			engine := &Engine{}
			plan := &SyncPlan{
				Mappings: []ResolvedMapping{
					{Source: src, Destination: "config/", Type: "dir"},
				},
				StagingDir: staging,
				LiveDir:    live,
				DryRun:     dryRun,
			}

			result, err := engine.ExecutePlan(plan)
			if err != nil {
				t.Fatalf("ExecutePlan: %v", err)
			}

			if result.FilesDeleted != 1 {
				t.Errorf("expected 1 deleted, got %d", result.FilesDeleted)
			}
			_, statErr := os.Stat(filepath.Join(live, "config", "core", "orphan.json"))
			if dryRun && statErr != nil {
				t.Error("dry run must not delete orphan.json")
			}
			if !dryRun && !os.IsNotExist(statErr) {
				t.Error("orphan.json should have been deleted")
			}
			if got := readTestFile(t, filepath.Join(live, "unmanaged", "safe.txt")); got != "safe" {
				t.Errorf("expected safe, got %q", got)
			}
		})
	}
}

func TestExecutePlan_DryRun(t *testing.T) {
	tmp := t.TempDir()

	src := filepath.Join(tmp, "src")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	writeTestFile(t, filepath.Join(src, "new.txt"), "new-content")
	writeTestFile(t, filepath.Join(src, "changed.txt"), "updated")
	writeTestFile(t, filepath.Join(live, "config", "changed.txt"), "original")
	writeTestFile(t, filepath.Join(live, "config", "orphan.txt"), "delete-me")
	writePriorManifest(t, live, "config/changed.txt", "config/orphan.txt")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: src, Destination: "config", Type: "dir"},
		},
		StagingDir: staging,
		LiveDir:    live,
		DryRun:     true,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	// Verify diff was computed.
	if result.DryRunDiff == nil {
		t.Fatal("expected DryRunDiff to be set")
	}
	if len(result.DryRunDiff.Added) != 1 {
		t.Errorf("expected 1 added, got %d: %v", len(result.DryRunDiff.Added), result.DryRunDiff.Added)
	}
	if len(result.DryRunDiff.Modified) != 1 {
		t.Errorf("expected 1 modified, got %d: %v", len(result.DryRunDiff.Modified), result.DryRunDiff.Modified)
	}
	if len(result.DryRunDiff.Deleted) != 1 {
		t.Errorf("expected 1 deleted, got %d: %v", len(result.DryRunDiff.Deleted), result.DryRunDiff.Deleted)
	}

	// Live dir should be unchanged (dry-run).
	got := readTestFile(t, filepath.Join(live, "config", "changed.txt"))
	if got != "original" {
		t.Errorf("dry-run should not modify live; got %q", got)
	}
	if _, err := os.Stat(filepath.Join(live, "config", "new.txt")); !os.IsNotExist(err) {
		t.Error("dry-run should not create new files in live")
	}
	got = readTestFile(t, filepath.Join(live, "config", "orphan.txt"))
	if got != "delete-me" {
		t.Errorf("dry-run should not delete files from live; got %q", got)
	}
}

func TestExecutePlan_ExcludePatterns(t *testing.T) {
	tmp := t.TempDir()

	src := filepath.Join(tmp, "src")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	writeTestFile(t, filepath.Join(src, "keep.txt"), "keep")
	writeTestFile(t, filepath.Join(src, "skip.log"), "skip")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: src, Destination: "data", Type: "dir"},
		},
		ExcludePatterns: []string{"**/*.log"},
		StagingDir:      staging,
		LiveDir:         live,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	// keep.txt should be synced.
	got := readTestFile(t, filepath.Join(live, "data", "keep.txt"))
	if got != "keep" {
		t.Errorf("expected keep, got %q", got)
	}

	// skip.log should be excluded.
	if _, err := os.Stat(filepath.Join(live, "data", "skip.log")); !os.IsNotExist(err) {
		t.Error("skip.log should have been excluded")
	}

	if result.FilesAdded != 1 {
		t.Errorf("expected 1 added, got %d", result.FilesAdded)
	}
}

func TestExecutePlan_ProtectedPaths(t *testing.T) {
	tmp := t.TempDir()

	src := filepath.Join(tmp, "src")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	// Source has a .resources directory (should be skipped).
	writeTestFile(t, filepath.Join(src, "keep.txt"), "keep")
	writeTestFile(t, filepath.Join(src, ".resources", "internal.bin"), "internal")

	// Live has a .resources directory that must be preserved.
	writeTestFile(t, filepath.Join(live, "data", ".resources", "existing.bin"), "preserve")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: src, Destination: "data", Type: "dir"},
		},
		StagingDir: staging,
		LiveDir:    live,
	}

	_, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	// .resources in live should be preserved.
	got := readTestFile(t, filepath.Join(live, "data", ".resources", "existing.bin"))
	if got != "preserve" {
		t.Errorf("expected preserve, got %q", got)
	}
}

func TestExecutePlan_ModifiedCounting(t *testing.T) {
	// Regression test: ensure modified files are counted correctly.
	tmp := t.TempDir()

	src := filepath.Join(tmp, "src")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	writeTestFile(t, filepath.Join(src, "existing.txt"), "new-version")
	writeTestFile(t, filepath.Join(live, "data", "existing.txt"), "old-version")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: src, Destination: "data", Type: "dir"},
		},
		StagingDir: staging,
		LiveDir:    live,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	if result.FilesAdded != 0 {
		t.Errorf("expected 0 added, got %d", result.FilesAdded)
	}
	if result.FilesModified != 1 {
		t.Errorf("expected 1 modified, got %d", result.FilesModified)
	}
}

func TestExecutePlan_DryRun_SkipsSymlinks(t *testing.T) {
	tmp := t.TempDir()

	src := filepath.Join(tmp, "src")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	// Source has a real file and a symlink.
	writeTestFile(t, filepath.Join(src, "real.txt"), "content")
	if err := os.Symlink(filepath.Join(src, "real.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Fatalf("creating symlink: %v", err)
	}

	// Live has one file in the managed dir so we can verify the diff is clean.
	writeTestFile(t, filepath.Join(live, "data", "real.txt"), "content")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: src, Destination: "data", Type: "dir"},
		},
		StagingDir: staging,
		LiveDir:    live,
		DryRun:     true,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	if result.DryRunDiff == nil {
		t.Fatal("expected DryRunDiff to be set")
	}

	// Symlink should not appear in any diff category.
	symlinkPath := "data/link.txt"
	for _, name := range result.DryRunDiff.Added {
		if name == symlinkPath {
			t.Error("symlink link.txt should not appear in Added")
		}
	}
	for _, name := range result.DryRunDiff.Modified {
		if name == symlinkPath {
			t.Error("symlink link.txt should not appear in Modified")
		}
	}
	for _, name := range result.DryRunDiff.Deleted {
		if name == symlinkPath {
			t.Error("symlink link.txt should not appear in Deleted")
		}
	}
}

func TestExecutePlan_OrphanCleanup_SkipsSymlinks(t *testing.T) {
	tmp := t.TempDir()

	src := filepath.Join(tmp, "src")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	// Source has one real file.
	writeTestFile(t, filepath.Join(src, "keep.txt"), "keep")

	// Live has the real file plus a symlink in the managed dir.
	writeTestFile(t, filepath.Join(live, "data", "keep.txt"), "keep")
	// Create a target for the symlink so we can verify it survives.
	writeTestFile(t, filepath.Join(tmp, "target.txt"), "target")
	if err := os.Symlink(filepath.Join(tmp, "target.txt"), filepath.Join(live, "data", "dangling-link")); err != nil {
		t.Fatalf("creating symlink in live: %v", err)
	}

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: src, Destination: "data", Type: "dir"},
		},
		StagingDir: staging,
		LiveDir:    live,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	// The symlink in live should be left alone (skipped, not deleted as orphan).
	if _, err := os.Lstat(filepath.Join(live, "data", "dangling-link")); err != nil {
		t.Error("symlink in live dir should have been skipped by orphan cleanup, not deleted")
	}

	// No files should have been deleted (keep.txt matches, symlink skipped).
	if result.FilesDeleted != 0 {
		t.Errorf("expected 0 deleted, got %d", result.FilesDeleted)
	}
}

func TestExecutePlan_SkipsSymlinks(t *testing.T) {
	tmp := t.TempDir()

	src := filepath.Join(tmp, "src")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	// Create a regular file and a symlink in the source directory.
	writeTestFile(t, filepath.Join(src, "real.txt"), "real-content")

	// Create a symlink pointing to the regular file.
	if err := os.Symlink(filepath.Join(src, "real.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Fatalf("creating symlink: %v", err)
	}

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: src, Destination: "data", Type: "dir"},
		},
		StagingDir: staging,
		LiveDir:    live,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	// Regular file should be synced.
	got := readTestFile(t, filepath.Join(live, "data", "real.txt"))
	if got != "real-content" {
		t.Errorf("expected real-content, got %q", got)
	}

	// Symlink should NOT be synced.
	if _, err := os.Lstat(filepath.Join(live, "data", "link.txt")); !os.IsNotExist(err) {
		t.Error("symlink link.txt should not have been synced to live")
	}

	if result.FilesAdded != 1 {
		t.Errorf("expected 1 added (only real.txt), got %d", result.FilesAdded)
	}
}

// TestExecutePlan_RootLevelFileMappingDoesNotOrphanUnmanagedPaths verifies that a
// file mapping whose destination is at the live-dir root (e.g. ".versions.json")
// does NOT cause orphan cleanup to delete files outside that specific file.
// Previously, computeManagedRoots used filepath.Dir(".versions.json") == "." which
// made isUnderManagedRoot return true for every path, wiping Ignition runtime files.
func TestExecutePlan_RootLevelFileMappingDoesNotOrphanUnmanagedPaths(t *testing.T) {
	tmp := t.TempDir()

	srcFile := filepath.Join(tmp, "src", ".versions.json")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	writeTestFile(t, srcFile, `{"version":"1.0"}`)

	// Pre-populate live with a file that should NOT be touched by orphan cleanup.
	writeTestFile(t, filepath.Join(live, "config", "resources", "local", "manifest.json"), "ignition-runtime")
	writeTestFile(t, filepath.Join(live, "db", "config.idb"), "ignition-db")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: srcFile, Destination: ".versions.json", Type: "file"},
		},
		StagingDir: staging,
		LiveDir:    live,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	// .versions.json should be written.
	got := readTestFile(t, filepath.Join(live, ".versions.json"))
	if got != `{"version":"1.0"}` {
		t.Errorf("unexpected .versions.json content: %q", got)
	}

	// Ignition runtime files must NOT be deleted by orphan cleanup.
	if _, err := os.Stat(filepath.Join(live, "config", "resources", "local", "manifest.json")); os.IsNotExist(err) {
		t.Error("config/resources/local/manifest.json was incorrectly deleted by orphan cleanup")
	}
	if _, err := os.Stat(filepath.Join(live, "db", "config.idb")); os.IsNotExist(err) {
		t.Error("db/config.idb was incorrectly deleted by orphan cleanup")
	}

	if result.FilesAdded != 1 {
		t.Errorf("expected 1 added, got %d", result.FilesAdded)
	}
	if result.FilesDeleted != 0 {
		t.Errorf("expected 0 deleted, got %d (orphan cleanup should not affect unmanaged paths)", result.FilesDeleted)
	}
}

func TestExecutePlan_OrphanCleanup_NestedManagedRoot(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	// Git source has only "Features" — "Audit" was removed.
	writeTestFile(t, filepath.Join(src, "Features", "config.json"), `{}`)

	// Live gateway still has "Audit" from a prior sync (the orphan).
	writeTestFile(t, filepath.Join(live, "config", "resources", "dev", "ignition", "audit-profile", "Audit", "config.json"), `{}`)
	writeTestFile(t, filepath.Join(live, "config", "resources", "dev", "ignition", "audit-profile", "Features", "config.json"), `{}`)
	writePriorManifest(t, live,
		"config/resources/dev/ignition/audit-profile/Audit/config.json",
		"config/resources/dev/ignition/audit-profile/Features/config.json")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: src, Destination: "config/resources/dev/ignition/audit-profile", Type: "dir"},
		},
		StagingDir: staging,
		LiveDir:    live,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}

	// "Audit" must be deleted — it is not in git.
	if _, err := os.Stat(filepath.Join(live, "config", "resources", "dev", "ignition", "audit-profile", "Audit")); !os.IsNotExist(err) {
		t.Error("Audit/ should have been deleted by orphan cleanup")
	}
	// "Features" must survive — it is in git.
	if _, err := os.Stat(filepath.Join(live, "config", "resources", "dev", "ignition", "audit-profile", "Features", "config.json")); err != nil {
		t.Error("Features/config.json should have been preserved")
	}
	if result.FilesDeleted != 1 {
		t.Errorf("expected 1 deleted, got %d", result.FilesDeleted)
	}
}

func TestExecutePlan_DryRun_NestedManagedRoot_DetectsOrphan(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	staging := filepath.Join(tmp, "staging")
	live := filepath.Join(tmp, "live")

	writeTestFile(t, filepath.Join(src, "keep.json"), `{}`)
	writeTestFile(t, filepath.Join(live, "config", "resources", "dev", "keep.json"), `{}`)
	writeTestFile(t, filepath.Join(live, "config", "resources", "dev", "orphan.json"), `{}`)
	writePriorManifest(t, live, "config/resources/dev/keep.json", "config/resources/dev/orphan.json")

	engine := &Engine{}
	plan := &SyncPlan{
		Mappings: []ResolvedMapping{
			{Source: src, Destination: "config/resources/dev", Type: "dir"},
		},
		StagingDir: staging,
		LiveDir:    live,
		DryRun:     true,
	}

	result, err := engine.ExecutePlan(plan)
	if err != nil {
		t.Fatalf("ExecutePlan: %v", err)
	}
	if result.DryRunDiff == nil {
		t.Fatal("expected DryRunDiff")
	}
	if len(result.DryRunDiff.Deleted) != 1 {
		t.Errorf("expected 1 deleted in dry-run diff, got %d: %v", len(result.DryRunDiff.Deleted), result.DryRunDiff.Deleted)
	}
}

// Helpers

// writePriorManifest records files as written by a previous sync.
func writePriorManifest(t *testing.T, live string, files ...string) {
	t.Helper()
	staged := make(map[string]bool, len(files))
	for _, f := range files {
		staged[f] = true
	}
	if err := os.MkdirAll(live, 0755); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(live, staged); err != nil {
		t.Fatal(err)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(data)
}
