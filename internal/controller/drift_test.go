package controller

import (
	"context"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	stokerv1alpha1 "github.com/knorrlabs/stoker-operator/api/v1alpha1"
	"github.com/knorrlabs/stoker-operator/pkg/conditions"
	stokertypes "github.com/knorrlabs/stoker-operator/pkg/types"
)

func TestDriftConditionLeavesReadyAlone(t *testing.T) {
	clean := &stokerv1alpha1.GatewayDrift{}
	dirty := &stokerv1alpha1.GatewayDrift{Modified: 1, Added: 2}
	tests := []struct {
		name          string
		drift         []*stokerv1alpha1.GatewayDrift
		status        metav1.ConditionStatus
		message       string
		syncedMessage string
	}{
		{"not checked", []*stokerv1alpha1.GatewayDrift{nil, nil}, metav1.ConditionUnknown,
			"No gateway has reported a drift check yet", "2/2 synced"},
		{"clean", []*stokerv1alpha1.GatewayDrift{clean, nil}, metav1.ConditionFalse,
			"No drift on 1 of 2 gateway(s) checked", "2/2 synced"},
		{"drifted", []*stokerv1alpha1.GatewayDrift{clean, dirty}, metav1.ConditionTrue,
			"Files changed since the last sync on: b (3)", "2/2 synced (1 drifted)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gs := &stokerv1alpha1.GatewaySync{}
			gs.Status.Conditions = []metav1.Condition{
				{Type: conditions.TypeRefResolved, Status: metav1.ConditionTrue},
				{Type: conditions.TypeProfilesValid, Status: metav1.ConditionTrue},
			}
			for i, name := range []string{"a", "b"} {
				gs.Status.DiscoveredGateways = append(gs.Status.DiscoveredGateways, stokerv1alpha1.DiscoveredGateway{
					Name: name, SyncStatus: stokertypes.SyncStatusSynced, Drift: tt.drift[i],
				})
			}

			r := &GatewaySyncReconciler{}
			r.updateAllGatewaysSyncedCondition(context.Background(), gs)
			r.updateDriftCondition(context.Background(), gs)
			r.updateReadyCondition(context.Background(), gs)

			drift := meta.FindStatusCondition(gs.Status.Conditions, conditions.TypeDriftDetected)
			if drift == nil || drift.Status != tt.status || drift.Message != tt.message {
				t.Errorf("DriftDetected = %+v, want %s %q", drift, tt.status, tt.message)
			}
			synced := meta.FindStatusCondition(gs.Status.Conditions, conditions.TypeAllGatewaysSynced)
			if synced == nil || synced.Message != tt.syncedMessage {
				t.Errorf("AllGatewaysSynced = %+v, want message %q", synced, tt.syncedMessage)
			}
			if !meta.IsStatusConditionTrue(gs.Status.Conditions, conditions.TypeReady) {
				t.Error("drift must not affect Ready")
			}
		})
	}
}

func TestDriftedFilesMetric(t *testing.T) {
	gs := &stokerv1alpha1.GatewaySync{ObjectMeta: metav1.ObjectMeta{Name: "drift-cr", Namespace: "drift-ns"}}
	gs.Status.DiscoveredGateways = []stokerv1alpha1.DiscoveredGateway{
		{Name: "a", Drift: &stokerv1alpha1.GatewayDrift{Modified: 1, Missing: 1}},
		{Name: "unchecked"},
	}
	before := testutil.CollectAndCount(gatewayDriftedFiles)
	observeGatewayMetrics(gs)
	if v := testutil.ToFloat64(gatewayDriftedFiles.WithLabelValues("drift-cr", "drift-ns", "a")); v != 2 {
		t.Errorf("gateway_drifted_files = %v, want 2", v)
	}
	if n := testutil.CollectAndCount(gatewayDriftedFiles); n != before+1 {
		t.Errorf("%d new series, want none for a gateway that has not been checked", n-before)
	}
	cleanupCRMetrics("drift-cr", "drift-ns")
	if n := testutil.CollectAndCount(gatewayDriftedFiles); n != before {
		t.Errorf("%d series left after cleanup", n-before)
	}
}
