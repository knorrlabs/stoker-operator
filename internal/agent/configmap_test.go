package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	stokertypes "github.com/knorrlabs/stoker-operator/pkg/types"
)

// TestConcurrentStatusWrites pins that gateways sharing a status ConfigMap can
// all report at the same moment, including the first time, when none exists.
// It needs a real API server: the fake client has no write conflicts to hit.
func TestConcurrentStatusWrites(t *testing.T) {
	env := &envtest.Environment{}
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		dirs, _ := filepath.Glob(filepath.Join("..", "..", "bin", "k8s", "*"))
		if len(dirs) == 0 {
			t.Skip("no envtest binaries, run make setup-envtest")
		}
		env.BinaryAssetsDirectory = dirs[0]
	}
	cfg, err := env.Start()
	if err != nil {
		t.Fatalf("starting envtest: %v", err)
	}
	t.Cleanup(func() { _ = env.Stop() })

	const gateways = 20
	clients := make([]client.Client, gateways)
	for i := range clients {
		clients[i], err = client.New(rest.CopyConfig(cfg), client.Options{Scheme: scheme.Scheme})
		if err != nil {
			t.Fatal(err)
		}
	}

	// The first round races to create the ConfigMap, the second to update it.
	for round := range 2 {
		commit := fmt.Sprintf("commit-%d", round)
		start := make(chan struct{})
		errs := make([]error, gateways)
		var wg sync.WaitGroup
		for i := range gateways {
			wg.Go(func() {
				<-start
				errs[i] = WriteStatusConfigMap(context.Background(), clients[i], "default", "test-cr",
					fmt.Sprintf("gw-%d", i), &stokertypes.GatewayStatus{SyncedCommit: commit})
			})
		}
		close(start)
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}

		cm := &corev1.ConfigMap{}
		key := client.ObjectKey{Name: StatusConfigMapName("test-cr"), Namespace: "default"}
		if err := clients[0].Get(context.Background(), key, cm); err != nil {
			t.Fatal(err)
		}
		if len(cm.Data) != gateways {
			t.Errorf("round %d: %d gateways in the ConfigMap, want %d", round, len(cm.Data), gateways)
		}
		for name, raw := range cm.Data {
			if want := fmt.Sprintf(`"syncedCommit":%q`, commit); !strings.Contains(raw, want) {
				t.Errorf("round %d: %s = %s, want %s", round, name, raw, want)
			}
		}
	}
}

// TestFailedStatusWriteIsRetried pins that a status the API server refused is
// written on a later check, although the commit is already synced and nothing
// has drifted since.
func TestFailedStatusWriteIsRetried(t *testing.T) {
	e := newDriftEnv(t)
	e.sync(t, true)

	down := true
	e.agent.K8sClient = interceptor.NewClient(e.k8s.(client.WithWatch), interceptor.Funcs{
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if down {
				return errors.New("API server unavailable")
			}
			return c.Patch(ctx, obj, patch, opts...)
		},
	})

	e.sync(t, false) // files synced and scanned, status lost
	if got := e.status(t).SyncStatus; got != stokertypes.SyncStatusPending {
		t.Fatalf("status = %q while writes fail, want the initial Pending", got)
	}
	e.tick() // still down
	down = false
	e.tick()

	got := e.status(t)
	if got.SyncStatus != stokertypes.SyncStatusSynced || got.SyncedCommit != driftCommit {
		t.Errorf("status after recovery = %q at %q, want Synced at %q", got.SyncStatus, got.SyncedCommit, driftCommit)
	}
}
