package syncengine

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// ManifestFileName is the file, at the root of the live directory, that lists
// every file the last successful sync wrote. Orphan cleanup deletes only files
// in this list, so files the gateway writes at runtime are never touched (#300).
const ManifestFileName = ".stoker-sync-manifest.json"

const manifestVersion = 1

type syncManifest struct {
	Version int      `json:"version"`
	Files   []string `json:"files"`
}

// readManifest returns the set of files the previous sync wrote. A missing,
// unreadable or unknown manifest yields an empty set, so cleanup deletes
// nothing rather than guess.
func readManifest(liveDir string) map[string]bool {
	files := make(map[string]bool)
	data, err := os.ReadFile(filepath.Join(liveDir, ManifestFileName))
	if err != nil {
		return files
	}
	var m syncManifest
	if err := json.Unmarshal(data, &m); err != nil || m.Version != manifestVersion {
		return files
	}
	for _, f := range m.Files {
		f = path.Clean(filepath.ToSlash(f))
		// Ignore entries that would escape the live directory.
		if !filepath.IsLocal(filepath.FromSlash(f)) {
			continue
		}
		files[f] = true
	}
	return files
}

// writeManifest atomically records the files this sync wrote.
func writeManifest(liveDir string, staged map[string]bool) error {
	files := make([]string, 0, len(staged))
	for f := range staged {
		files = append(files, path.Clean(f))
	}
	sort.Strings(files)
	data, err := json.MarshalIndent(syncManifest{Version: manifestVersion, Files: files}, "", "  ")
	if err != nil {
		return err
	}
	target := filepath.Join(liveDir, ManifestFileName)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return fmt.Errorf("writing sync manifest: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("writing sync manifest: %w", err)
	}
	return nil
}

// orphanCandidates returns the files a sync should delete: those the previous
// sync wrote that are no longer staged, still under a managed root, and not
// protected or excluded. Results are sorted.
func orphanCandidates(previous, staged, managedRoots map[string]bool, excludes []string) []string {
	var out []string
	for rel := range previous {
		if staged[rel] || rel == ManifestFileName {
			continue
		}
		if IsProtected(rel) || ShouldExclude(rel, excludes) {
			continue
		}
		if !isUnderManagedRoot(rel, managedRoots) {
			continue
		}
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

// isRegularFileInTree reports whether rel names a regular file in liveDir
// reached without following a symlink at any path component.
func isRegularFileInTree(liveDir, rel string) bool {
	cur := liveDir
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		cur = filepath.Join(cur, p)
		info, err := os.Lstat(cur)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
		if i < len(parts)-1 && !info.IsDir() {
			return false
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}
