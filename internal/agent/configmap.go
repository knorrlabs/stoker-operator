package agent

import (
	"context"
	"encoding/json"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	stokertypes "github.com/knorrlabs/stoker-operator/pkg/types"
)

// MetadataConfigMapName returns the metadata ConfigMap name for a CR.
func MetadataConfigMapName(crName string) string {
	return fmt.Sprintf("stoker-metadata-%s", crName)
}

// StatusConfigMapName returns the status ConfigMap name for a CR.
func StatusConfigMapName(crName string) string {
	return fmt.Sprintf("stoker-status-%s", crName)
}

// Metadata holds the data read from the metadata ConfigMap.
type Metadata struct {
	Commit   string
	Ref      string
	GitURL   string
	Paused   string
	Profiles string
	AuthType string
}

// ReadMetadataConfigMap reads the metadata ConfigMap and returns its data.
func ReadMetadataConfigMap(ctx context.Context, c client.Client, namespace, crName string) (*Metadata, error) {
	cm := &corev1.ConfigMap{}
	key := types.NamespacedName{
		Name:      MetadataConfigMapName(crName),
		Namespace: namespace,
	}

	if err := c.Get(ctx, key, cm); err != nil {
		if errors.IsForbidden(err) {
			logf.FromContext(ctx).Error(err, "RBAC permission denied — cannot read metadata ConfigMap",
				"configmap", key.Name, "namespace", namespace)
		}
		return nil, fmt.Errorf("reading metadata ConfigMap %s: %w", key.Name, err)
	}

	return &Metadata{
		Commit:   cm.Data["commit"],
		Ref:      cm.Data["ref"],
		GitURL:   cm.Data["gitURL"],
		Paused:   cm.Data["paused"],
		Profiles: cm.Data["profiles"],
		AuthType: cm.Data["authType"],
	}, nil
}

// ParseResolvedProfiles deserializes the profiles JSON from the metadata ConfigMap.
func ParseResolvedProfiles(raw string) (map[string]*stokertypes.ResolvedProfile, error) {
	if raw == "" {
		return nil, nil
	}
	var profiles map[string]*stokertypes.ResolvedProfile
	if err := json.Unmarshal([]byte(raw), &profiles); err != nil {
		return nil, fmt.Errorf("parsing resolved profiles: %w", err)
	}
	return profiles, nil
}

// WriteStatusConfigMap writes the agent's status to its key in the status
// ConfigMap, creating the ConfigMap if it does not exist. Every gateway of a CR
// shares that ConfigMap, so this patches one key without a resourceVersion:
// agents that write at the same moment neither conflict nor overwrite each other.
func WriteStatusConfigMap(ctx context.Context, c client.Client, namespace, crName, gatewayName string, status *stokertypes.GatewayStatus) error {
	statusJSON, err := json.Marshal(status)
	if err != nil {
		return fmt.Errorf("marshaling status: %w", err)
	}
	data := map[string]string{gatewayName: string(statusJSON)}

	patch, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return fmt.Errorf("marshaling status patch: %w", err)
	}

	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
		Name:      StatusConfigMapName(crName),
		Namespace: namespace,
	}}
	patchKey := func() error {
		return c.Patch(ctx, cm.DeepCopy(), client.RawPatch(types.MergePatchType, patch))
	}

	err = patchKey()
	if errors.IsNotFound(err) {
		created := cm.DeepCopy()
		created.Labels = map[string]string{
			"app.kubernetes.io/managed-by": "stoker-agent",
			stokertypes.LabelCRName:        crName,
		}
		created.Data = data
		if err = c.Create(ctx, created); errors.IsAlreadyExists(err) {
			err = patchKey() // another agent created it first
		}
	}
	if errors.IsForbidden(err) {
		logf.FromContext(ctx).Error(err, "RBAC permission denied: cannot write status ConfigMap",
			"configmap", cm.Name, "namespace", namespace,
			"hint", fmt.Sprintf("ensure agent RBAC: kubectl create rolebinding stoker-agent -n %s --clusterrole=stoker-agent --serviceaccount=%s:<service-account>", namespace, namespace))
		return fmt.Errorf("writing status ConfigMap (permission denied): %w", err)
	}
	if err != nil {
		return fmt.Errorf("writing status ConfigMap %s: %w", cm.Name, err)
	}
	return nil
}
