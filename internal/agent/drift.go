package agent

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	"github.com/knorrlabs/stoker-operator/internal/syncengine"
	"github.com/knorrlabs/stoker-operator/pkg/conditions"
	stokertypes "github.com/knorrlabs/stoker-operator/pkg/types"
)

// refreshStatus republishes the gateway's status without a sync, if the drift
// result changed or the last write failed. The caller holds syncMu.
func (a *Agent) refreshStatus(ctx context.Context, meta *Metadata) {
	profile, _, err := a.lookupProfile(meta)
	driftChanged := err == nil && !profile.Paused && !profile.DryRun && a.checkDrift(ctx, profile)
	if a.lastStatus == nil || (!driftChanged && !a.statusUnpublished) {
		return
	}
	if err := a.writeStatus(ctx, a.lastStatus); err != nil {
		logf.FromContext(ctx).WithName("status").Error(err, "failed to write status ConfigMap, retrying on the next check")
	}
}

// checkDrift compares the gateway's files with the last sync and records the
// result in a.drift. It only reads files: nothing is reverted. Reports whether
// the result changed. The caller holds syncMu.
func (a *Agent) checkDrift(ctx context.Context, profile *stokertypes.ResolvedProfile) bool {
	log := logf.FromContext(ctx).WithName("drift")

	if a.baseline == nil {
		// Dry run or paused profile: there is no sync to compare with.
		changed := a.drift != nil
		a.drift = nil
		a.Metrics.DriftedFiles.Reset()
		return changed
	}
	if !a.gatewayStarted {
		return false
	}

	found, err := a.baseline.Check(profile.DriftIgnorePatterns, syncedProjectDirs(a.baseline.Files()))
	if err != nil {
		log.Error(err, "drift check failed, keeping the previous result")
		return false
	}

	a.Metrics.DriftedFiles.WithLabelValues("modified").Set(float64(len(found.Modified)))
	a.Metrics.DriftedFiles.WithLabelValues("missing").Set(float64(len(found.Missing)))
	a.Metrics.DriftedFiles.WithLabelValues("added").Set(float64(len(found.Added)))

	previous := a.drift
	current := driftStatus(found, previous, time.Now())
	if reflect.DeepEqual(previous, current) {
		return false
	}
	a.drift = current

	switch {
	case current.Total() > 0:
		log.Info("gateway files differ from the last sync",
			"modified", found.Modified, "missing", found.Missing, "added", found.Added)
		a.event(corev1.EventTypeWarning, conditions.ReasonDriftDetected,
			"%d file(s) on %s changed since the last sync: %s", current.Total(), a.Config.GatewayName, describeDrift(current))
	case previous != nil && previous.Total() > 0:
		log.Info("gateway files match the last sync again")
		a.event(corev1.EventTypeNormal, conditions.ReasonDriftResolved,
			"Files on %s match the last sync again", a.Config.GatewayName)
	}
	return true
}

// writeStatus publishes the agent's status with the latest drift result and
// keeps it, so refreshStatus can republish it.
func (a *Agent) writeStatus(ctx context.Context, status *stokertypes.GatewayStatus) error {
	published := *status
	published.Drift = a.drift
	a.lastStatus = &published
	err := WriteStatusConfigMap(ctx, a.K8sClient, a.Config.CRNamespace, a.Config.CRName, a.Config.GatewayName, &published)
	a.statusUnpublished = err != nil
	return err
}

// syncedProjectDirs returns the directory of every Ignition project that has at
// least one synced file. Only there does an unknown file mean someone added it:
// under config/ the gateway creates resources of its own, and a project with no
// synced files is not managed from Git.
func syncedProjectDirs(files []string) []string {
	seen := make(map[string]bool)
	for _, f := range files {
		if parts := strings.SplitN(f, "/", 3); len(parts) == 3 && parts[0] == "projects" {
			seen[parts[0]+"/"+parts[1]] = true
		}
	}
	dirs := make([]string, 0, len(seen))
	for dir := range seen {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	return dirs
}

// driftStatus summarizes a check result. DetectedAt carries over from the
// previous result while the gateway stays drifted.
func driftStatus(found *syncengine.Drift, previous *stokertypes.DriftStatus, now time.Time) *stokertypes.DriftStatus {
	status := &stokertypes.DriftStatus{
		Modified: int32(len(found.Modified)),
		Missing:  int32(len(found.Missing)),
		Added:    int32(len(found.Added)),
	}
	if found.Total() == 0 {
		return status
	}
	files := slices.Concat(found.Modified, found.Missing, found.Added)
	status.Files = slices.Clone(files[:min(len(files), stokertypes.MaxDriftFiles)])
	status.DetectedAt = now.UTC().Format(time.RFC3339)
	if previous != nil && previous.DetectedAt != "" {
		status.DetectedAt = previous.DetectedAt
	}
	return status
}

// describeDrift lists a few drifted paths for an event message, which
// Kubernetes caps at 1024 bytes.
func describeDrift(d *stokertypes.DriftStatus) string {
	const maxNamed = 3
	named := d.Files[:min(len(d.Files), maxNamed)]
	msg := strings.Join(named, ", ")
	if rest := int(d.Total()) - len(named); rest > 0 {
		msg = fmt.Sprintf("%s and %d more", msg, rest)
	}
	return msg
}
