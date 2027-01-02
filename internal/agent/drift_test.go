package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/knorrlabs/stoker-operator/internal/ignition"
	"github.com/knorrlabs/stoker-operator/internal/syncengine"
	stokertypes "github.com/knorrlabs/stoker-operator/pkg/types"
)

const (
	driftCommit   = "abc123def456"
	driftProfiles = `{"default":{"mappings":[{"source":"config","destination":"config"},{"source":"projects","destination":"projects"}],"syncPeriod":30,"designerSessionPolicy":"proceed"}}`
)

type driftEnv struct {
	agent   *Agent
	k8s     client.Client
	events  *record.FakeRecorder
	dataDir string
}

func newDriftEnv(t *testing.T) *driftEnv {
	t.Helper()
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	repoDir, dataDir := t.TempDir(), t.TempDir()
	putFile(t, repoDir, "config/a.json", `{"x":1}`)
	putFile(t, repoDir, "projects/demo/project.json", `{"title":"Demo"}`)

	meta := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: MetadataConfigMapName("test-cr"), Namespace: "test-ns"},
		Data: map[string]string{
			"commit": driftCommit, "ref": "main", "gitURL": "https://example.invalid/r.git", "profiles": driftProfiles,
		},
	}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "gw-0", Namespace: "test-ns"}}
	k8s := fake.NewClientBuilder().WithScheme(s).WithObjects(meta, pod).Build()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	events := record.NewFakeRecorder(20)
	return &driftEnv{
		k8s: k8s, events: events, dataDir: dataDir,
		agent: &Agent{
			Config: &Config{
				CRName: "test-cr", CRNamespace: "test-ns",
				PodName: "gw-0", PodNamespace: "test-ns", GatewayName: "gw-0",
				RepoPath: repoDir, DataPath: dataDir, ProfileName: "default",
			},
			K8sClient:    k8s,
			SyncEngine:   &syncengine.Engine{},
			IgnitionAPI:  &ignition.Client{BaseURL: srv.URL, HTTPClient: &http.Client{Timeout: 5 * time.Second}},
			HealthServer: NewHealthServer(":0"),
			Metrics:      NewAgentMetrics(),
			Recorder:     events,
			crRef:        &unstructured.Unstructured{},
		},
	}
}

func putFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func (e *driftEnv) sync(t *testing.T, initial bool) {
	t.Helper()
	if err := e.agent.syncOnce(context.Background(), driftCommit, "main", initial, driftProfiles); err != nil {
		t.Fatalf("syncOnce: %v", err)
	}
}

// tick is what the watcher's fallback timer triggers. The commit is unchanged,
// so it must never sync.
func (e *driftEnv) tick() {
	e.agent.handleSyncTrigger(context.Background(), "https://example.invalid/r.git")
}

func (e *driftEnv) status(t *testing.T) stokertypes.GatewayStatus {
	t.Helper()
	cm := &corev1.ConfigMap{}
	key := client.ObjectKey{Name: StatusConfigMapName("test-cr"), Namespace: "test-ns"}
	if err := e.k8s.Get(context.Background(), key, cm); err != nil {
		t.Fatal(err)
	}
	var st stokertypes.GatewayStatus
	if err := json.Unmarshal([]byte(cm.Data["gw-0"]), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

// driftEvents drains the recorder and returns the drift events in it.
func (e *driftEnv) driftEvents() []string {
	var out []string
	for {
		select {
		case ev := <-e.events.Events:
			if strings.Contains(ev, "Drift") {
				out = append(out, ev)
			}
		default:
			return out
		}
	}
}

func TestDriftIsReportedAndNotReverted(t *testing.T) {
	e := newDriftEnv(t)
	e.sync(t, true)
	if st := e.status(t); st.Drift != nil {
		t.Fatalf("drift = %+v before the gateway started, want nil", st.Drift)
	}

	// Commissioning rewrites a synced file. That is not drift.
	putFile(t, e.dataDir, "config/a.json", `{"x":"default"}`)
	e.tick()
	if st := e.status(t); st.Drift != nil {
		t.Fatalf("drift = %+v during commissioning, want nil", st.Drift)
	}

	e.agent.gatewayStarted = true // set by postCommissionSync
	e.sync(t, false)
	if st := e.status(t); st.Drift == nil || st.Drift.Total() != 0 {
		t.Fatalf("drift = %+v after the post-commission sync, want a clean check", st.Drift)
	}

	putFile(t, e.dataDir, "config/a.json", `{"x":2}`)
	putFile(t, e.dataDir, "config/made-by-ignition.json", `{}`)
	putFile(t, e.dataDir, "projects/demo/view.json", `{}`)
	putFile(t, e.dataDir, "projects/unmanaged/project.json", `{}`)
	e.tick()

	st := e.status(t)
	if st.SyncStatus != stokertypes.SyncStatusSynced || st.SyncedCommit != driftCommit {
		t.Errorf("status = %s at %q, want Synced at %s", st.SyncStatus, st.SyncedCommit, driftCommit)
	}
	if st.Drift == nil || st.Drift.Modified != 1 || st.Drift.Added != 1 || st.Drift.Missing != 0 || st.Drift.DetectedAt == "" {
		t.Fatalf("drift = %+v, want 1 modified and 1 added", st.Drift)
	}
	if want := []string{"config/a.json", "projects/demo/view.json"}; !reflect.DeepEqual(st.Drift.Files, want) {
		t.Errorf("files = %v, want %v", st.Drift.Files, want)
	}
	if got, _ := os.ReadFile(filepath.Join(e.dataDir, "config/a.json")); string(got) != `{"x":2}` {
		t.Errorf("the hand edit was reverted: %s", got)
	}
	if ev := e.driftEvents(); len(ev) != 1 || !strings.Contains(ev[0], "DriftDetected") {
		t.Errorf("events = %v, want one DriftDetected", ev)
	}

	// The same drift is not announced again, and keeps its start time.
	detectedAt := st.Drift.DetectedAt
	e.tick()
	if ev := e.driftEvents(); len(ev) != 0 {
		t.Errorf("events = %v for unchanged drift, want none", ev)
	}
	if got := e.status(t).Drift.DetectedAt; got != detectedAt {
		t.Errorf("detectedAt moved from %s to %s", detectedAt, got)
	}

	putFile(t, e.dataDir, "config/a.json", `{"x":1}`)
	if err := os.Remove(filepath.Join(e.dataDir, "projects/demo/view.json")); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if st := e.status(t); st.Drift == nil || st.Drift.Total() != 0 || st.Drift.DetectedAt != "" {
		t.Errorf("drift = %+v after the edits were undone, want none", st.Drift)
	}
	if ev := e.driftEvents(); len(ev) != 1 || !strings.Contains(ev[0], "DriftResolved") {
		t.Errorf("events = %v, want one DriftResolved", ev)
	}
}

func TestDriftClearsWhenSyncOverwritesIt(t *testing.T) {
	e := newDriftEnv(t)
	e.agent.gatewayStarted = true
	e.sync(t, false)
	putFile(t, e.dataDir, "config/a.json", `{"x":2}`)
	putFile(t, e.dataDir, "projects/demo/view.json", `{}`)
	e.tick()

	e.sync(t, false)
	// The sync restores the synced file. It never deletes a file it did not
	// write, so the added one is still there and still reported.
	if d := e.status(t).Drift; d == nil || d.Modified != 0 || d.Added != 1 {
		t.Errorf("drift = %+v after a sync, want only the added file", d)
	}
}

func TestDriftIgnorePatterns(t *testing.T) {
	e := newDriftEnv(t)
	e.agent.gatewayStarted = true
	e.sync(t, false)
	putFile(t, e.dataDir, "config/a.json", `{"x":2}`)

	e.agent.refreshStatus(context.Background(), &Metadata{Profiles: `{"default":{"driftIgnorePatterns":["config/**"]}}`})
	if d := e.status(t).Drift; d == nil || d.Total() != 0 {
		t.Errorf("drift = %+v, want the ignored file left out", d)
	}
}

func TestDriftStatusCapsFiles(t *testing.T) {
	found := &syncengine.Drift{}
	for range 25 {
		found.Modified = append(found.Modified, "f")
	}
	st := driftStatus(found, nil, time.Now())
	if st.Modified != 25 || len(st.Files) != stokertypes.MaxDriftFiles {
		t.Errorf("modified = %d with %d files, want 25 with %d", st.Modified, len(st.Files), stokertypes.MaxDriftFiles)
	}
	if got := describeDrift(st); got != "f, f, f and 22 more" {
		t.Errorf("describeDrift = %q", got)
	}
}
