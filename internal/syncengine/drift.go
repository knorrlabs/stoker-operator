package syncengine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// maxNormalizeSize is the largest file loaded into memory to be normalized
// before hashing. Larger files are hashed as they are.
const maxNormalizeSize = 8 << 20

// NormalizeFunc rewrites a file's content into a canonical form before it is
// fingerprinted, so that differences the caller considers meaningless do not
// count as drift. rel is slash-separated and relative to the live directory.
type NormalizeFunc func(rel string, data []byte) []byte

// Baseline records what a sync wrote, so that a later check can tell which of
// those files something else has changed since.
type Baseline struct {
	liveDir      string
	files        map[string]*baselineFile
	managedRoots map[string]bool
	excludes     []string
	normalize    NormalizeFunc
}

type baselineFile struct {
	fingerprint string
	// verified is the live file's info when its content last matched the
	// fingerprint. While it is unchanged the file is not read again.
	verified os.FileInfo
}

// Drift lists files in the live directory that differ from what the last sync
// wrote. Paths are slash-separated, relative to the live directory, and sorted.
type Drift struct {
	Modified []string // synced, then changed
	Missing  []string // synced, then deleted
	Added    []string // never synced, found inside a watched directory
}

// Total returns the number of drifted files.
func (d *Drift) Total() int {
	return len(d.Modified) + len(d.Missing) + len(d.Added)
}

// newBaseline fingerprints the staged files. It reads staging rather than the
// live directory, so a change made right after the merge is still seen.
func newBaseline(plan *SyncPlan, staged, managedRoots map[string]bool, excludes []string) (*Baseline, error) {
	b := &Baseline{
		liveDir:      plan.LiveDir,
		files:        make(map[string]*baselineFile, len(staged)),
		managedRoots: managedRoots,
		excludes:     excludes,
		normalize:    plan.Normalize,
	}
	for rel := range staged {
		fp, err := fingerprint(filepath.Join(plan.StagingDir, filepath.FromSlash(rel)), rel, plan.Normalize)
		if err != nil {
			return nil, fmt.Errorf("fingerprinting %s: %w", rel, err)
		}
		b.files[rel] = &baselineFile{fingerprint: fp}
	}
	return b, nil
}

// Files returns the paths the sync wrote, in no particular order.
func (b *Baseline) Files() []string {
	out := make([]string, 0, len(b.files))
	for rel := range b.files {
		out = append(out, rel)
	}
	return out
}

// Check compares the live directory with the baseline. Files matching an
// ignore pattern are skipped. Files that were never synced count only inside
// addedDirs, because a gateway also creates files of its own elsewhere.
// Check is not safe for concurrent use.
func (b *Baseline) Check(ignore, addedDirs []string) (*Drift, error) {
	drift := &Drift{}
	for rel, f := range b.files {
		if ShouldExclude(rel, ignore) {
			continue
		}
		livePath := filepath.Join(b.liveDir, filepath.FromSlash(rel))
		info, err := os.Lstat(livePath)
		if os.IsNotExist(err) {
			drift.Missing = append(drift.Missing, rel)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("checking %s: %w", rel, err)
		}
		if f.verified != nil && sameFileState(f.verified, info) {
			continue
		}
		if info.Mode().IsRegular() {
			// The sync wrote this file readable, so one that can no longer
			// be read has been changed and falls through to Modified.
			if fp, err := fingerprint(livePath, rel, b.normalize); err == nil && fp == f.fingerprint {
				f.verified = info
				continue
			}
		}
		f.verified = nil
		drift.Modified = append(drift.Modified, rel)
	}

	for _, dir := range addedDirs {
		added, err := b.untracked(dir, ignore)
		if err != nil {
			return nil, err
		}
		drift.Added = append(drift.Added, added...)
	}

	slices.Sort(drift.Modified)
	slices.Sort(drift.Missing)
	slices.Sort(drift.Added)
	drift.Added = slices.Compact(drift.Added)
	return drift, nil
}

// untracked returns the regular files under dir that the sync manages but did
// not write.
func (b *Baseline) untracked(dir string, ignore []string) ([]string, error) {
	var out []string
	root := filepath.Join(b.liveDir, filepath.FromSlash(dir))
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil // removed while walking, or never there
		}
		if err != nil {
			return err
		}
		relPath, err := filepath.Rel(b.liveDir, p)
		if err != nil {
			return err
		}
		rel := path.Clean(filepath.ToSlash(relPath))
		if IsProtected(rel) || ShouldExclude(rel, b.excludes) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || b.files[rel] != nil || strings.Contains(path.Base(rel), tempFileInfix) {
			return nil
		}
		if ShouldExclude(rel, ignore) || !isUnderManagedRoot(rel, b.managedRoots) {
			return nil
		}
		out = append(out, rel)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scanning %s for added files: %w", dir, err)
	}
	return out, nil
}

// sameFileState reports whether a file looks untouched since a was taken.
func sameFileState(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.Mode() == b.Mode() && a.ModTime().Equal(b.ModTime())
}

// fingerprint hashes a file's content, normalized when normalize is set.
func fingerprint(file, rel string, normalize NormalizeFunc) (string, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return "", err
	}
	if normalize == nil || info.Size() > maxNormalizeSize {
		return sha256File(file)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(normalize(rel, data))
	return hex.EncodeToString(sum[:]), nil
}
