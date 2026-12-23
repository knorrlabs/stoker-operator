---
sidebar_position: 1
title: Quickstart
description: Install Stoker, sync one Ignition gateway from a public Git repository, and verify the result.
---

# Quickstart

In this tutorial you install the Stoker operator, point it at a public example repository, and deploy one Ignition gateway that receives its projects and configuration from Git. It takes about 10 minutes, most of it waiting for Ignition to commission.

## Before you begin

You need:

- A Kubernetes cluster running 1.36 or later. Stoker v0.8.3 and later is supported on Kubernetes 1.36 or later; see [Kubernetes version compatibility](./upgrading.md#kubernetes-version-compatibility). The agent runs as a native sidecar, which needs Kubernetes 1.29 or later.
- `kubectl`, configured for that cluster.
- Helm 3.
- `jq`, to read the status ConfigMap in the verify steps.
- `curl`, to query the gateway API.

:::tip Need a cluster?
Install [kind](https://kind.sigs.k8s.io/docs/user/quick-start/#installation), then create a cluster:

```bash
kind create cluster --name stoker-quickstart
kubectl cluster-info
```
:::

## 1. Install cert-manager

Stoker's injection webhook needs a TLS certificate, which cert-manager issues. If cert-manager is already installed, skip to the next step.

```bash
kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/v1.17.2/cert-manager.yaml
kubectl wait --for=condition=Available deployment --all -n cert-manager --timeout=120s
```

The output ends with three `condition met` lines, one per cert-manager deployment. For other install methods, see the [cert-manager installation docs](https://cert-manager.io/docs/installation/).

## 2. Install the Stoker operator

1. Install the chart:

   ```bash
   helm install stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
     -n stoker-system --create-namespace
   ```

2. Wait for the controller and its webhook certificate to be ready:

   ```bash
   kubectl wait --for=condition=Available deployment --all -n stoker-system --timeout=120s
   kubectl wait --for=condition=Ready certificate --all -n stoker-system --timeout=120s
   ```

3. List the pods:

   ```bash
   kubectl get pods -n stoker-system
   ```

   The output is similar to:

   ```text
   NAME                                                         READY   STATUS    RESTARTS   AGE
   stoker-stoker-operator-controller-manager-6d9c7b8f5d-2kq4x   1/1     Running   0          40s
   stoker-stoker-operator-controller-manager-6d9c7b8f5d-wx7lp   1/1     Running   0          40s
   ```

   The chart runs two replicas by default. One holds the leader lock and reconciles; both serve the injection webhook.

:::warning Wait for the certificate
Don't create the gateway until the certificate is ready. The webhook's default `failurePolicy` is `Ignore`, so a pod created while the webhook is unreachable starts without the Stoker sidecar.
:::

## 3. Create the namespace and API key Secret

This tutorial uses [`etknorr/test-ignition-project`](https://github.com/etknorr/test-ignition-project), a public example repository. It contains two gateway configurations, `ignition-blue` and `ignition-red`, each with its own `projects/` and `config/` directories. You sync `ignition-blue` to one gateway.

The agent calls the gateway's scan API after each sync, and authenticates with an API key. Create a namespace and a Secret that holds the key:

```bash
kubectl create namespace quickstart
kubectl create secret generic gw-api-key -n quickstart \
  --from-literal=apiKey="ignition-api-key:CYCSdRgW6MHYkeIXhH-BMqo1oaqfTdFi8tXvHJeCKmY"
```

The output is:

```text
namespace/quickstart created
secret/gw-api-key created
```

The matching API token resource lives in the repository at `services/ignition-blue/config/resources/core/ignition/api-token/ignition-api-key`. The gateway accepts the key only after Stoker has synced the `config/` directory.

:::warning
This API key belongs to the example repository only. Never reuse example credentials. [Generate unique API tokens](https://www.docs.inductiveautomation.com/docs/8.3/platform/security/api-keys#using-api-keys) for each gateway in your own deployments.
:::

The repository is public, so you don't need git credentials.

## 4. Create a GatewaySync

The GatewaySync resource names the Git repository and the sync profiles. The default gateway port (8088) and TLS setting (off) match the Ignition Helm chart, so you only set the API key Secret:

```bash
cat <<'EOF' | kubectl apply -f -
apiVersion: stoker.io/v1alpha1
kind: GatewaySync
metadata:
  name: quickstart
  namespace: quickstart
spec:
  git:
    repo: "https://github.com/etknorr/test-ignition-project.git"
    ref: "main"
  gateway:
    api:
      secretName: gw-api-key
  sync:
    profiles:
      standard:
        mappings:
          - source: "services/ignition-blue/projects/"
            destination: "projects/"
            type: dir
            required: true
          - source: "services/ignition-blue/config/"
            destination: "config/"
            type: dir
        syncPeriod: 30
EOF
```

Check that the controller resolved the git ref:

```bash
kubectl get gatewaysyncs -n quickstart
```

The output is similar to:

```text
NAME         REF    GATEWAYS     READY   STATUS                         AGE
quickstart   main   0/0 synced   False   Waiting for gateways to sync   15s
```

`REF` shows `main`, so the controller resolved the branch. `READY` stays `False` until a gateway reports in. `kubectl get gs -o wide` adds three columns: `COMMIT` (the commit the controller wants gateways on), `PROFILES`, and `LAST SYNC` (when the controller last resolved a new commit; per-gateway sync times are under `status.discoveredGateways`).

## 5. Deploy an Ignition gateway

Install the gateway with the [official Ignition Helm chart](https://charts.ia.io) and the Stoker annotations.

1. Add the chart repository:

   ```bash
   helm repo add inductiveautomation https://charts.ia.io
   helm repo update
   ```

2. Create a values file that enables auto-commissioning and requests the Stoker sidecar:

   ```yaml title="ignition-values.yaml"
   commissioning:
     edition: standard
     acceptIgnitionEULA: true

   gateway:
     preconfigure:
       additionalCmds:
         - |
           [ -f "/data/commissioning.json" ] || echo "{}" > /data/commissioning.json

   podAnnotations:
     stoker.io/inject: "true"
     stoker.io/cr-name: quickstart
     stoker.io/profile: standard
   ```

   The annotations do the following:

   | Annotation | Value | Purpose |
   |---|---|---|
   | `stoker.io/inject` | `"true"` | Requests sidecar injection |
   | `stoker.io/cr-name` | `"quickstart"` | Links the pod to the GatewaySync |
   | `stoker.io/profile` | `"standard"` | Selects the profile from `spec.sync.profiles` |

3. Install the chart. This tutorial was tested with chart version 0.2.5 (Ignition 8.3.10):

   ```bash
   helm upgrade --install ignition inductiveautomation/ignition \
     -n quickstart --version 0.2.5 -f ignition-values.yaml
   ```

   The webhook injects the sidecar only when a pod is created, so the operator and the GatewaySync must exist before the gateway pod starts.

4. Wait for the gateway pod to become ready. Commissioning usually takes two to three minutes:

   ```bash
   kubectl wait --for=condition=Ready pod/ignition-gateway-0 -n quickstart --timeout=10m
   kubectl get pods -n quickstart
   ```

   The output is similar to:

   ```text
   NAME                 READY   STATUS    RESTARTS   AGE
   ignition-gateway-0   2/2     Running   0          3m
   ```

   `2/2` counts the gateway container and the `stoker-agent` sidecar. While the pod starts, `STATUS` moves through `Init:0/2`, `Init:1/2` and `PodInitializing`. The agent finishes the first file sync before the gateway container starts.

## 6. Verify the sync

### Confirm sidecar injection

```bash
kubectl get pod ignition-gateway-0 -n quickstart \
  -o 'custom-columns=NAME:.metadata.name,SIDECARS:.spec.initContainers[*].name,STATUS:.status.phase'
```

The output is:

```text
NAME                 SIDECARS                    STATUS
ignition-gateway-0   stoker-agent,preconfigure   Running
```

`stoker-agent` comes first. It runs as a native sidecar (an init container with `restartPolicy: Always`), so it keeps running alongside the gateway. If `stoker-agent` is missing, see [Sidecar not injected](./reference/troubleshooting.md#sidecar-not-injected).

### Check the GatewaySync status

```bash
kubectl get gs -n quickstart
```

The gateway must finish commissioning before its first successful scan, so allow a few minutes. The output is then:

```text
NAME         REF    GATEWAYS     READY   STATUS                AGE
quickstart   main   1/1 synced   True    All gateways synced   5m
```

If `GATEWAYS` stays at `0/1 synced`, see [Gateways stay at 0/N synced](./reference/troubleshooting.md#gateways-stay-at-0n-synced).

For conditions and per-gateway details, describe the resource:

```bash
kubectl describe gatewaysync quickstart -n quickstart
```

Look for:

- **Conditions:** `ProfilesValid`, `RefResolved`, `SidecarInjected`, `AllGatewaysSynced` (message `1/1 synced`) and `Ready` (message `All gateways synced`), all `True`.
- **Discovered Gateways:** the pod `ignition-gateway-0` with sync status `Synced` and the commit hash.

### Check events

```bash
kubectl get events -n quickstart --sort-by=.lastTimestamp | tail -15
```

Expect a `GatewaysDiscovered` event and `SyncCompleted` events on the GatewaySync, for example `Sync completed on ignition-gateway-0: commit 4d1916038db1, N file(s) changed`.

### Read the agent logs

```bash
kubectl logs -n quickstart ignition-gateway-0 -c stoker-agent --tail=20
```

Look for these lines, in order:

- `clone complete`: the agent cloned the repository.
- `initial sync complete, startup probe now passing`: the files were written before the gateway container started.
- `gateway responsive, running post-commission re-sync`, then `post-commission sync complete`: after Ignition finished commissioning, the agent re-applied the files and triggered a scan.

A `gateway health check failed (expected on initial sync)` line is normal, because the gateway isn't running yet during the initial sync. After you change the ref in [Explore](#explore), you also see `new commit detected`.

In steady state the agent logs nothing while the commit stays the same. Per-sync details are in the status ConfigMap and in `SyncCompleted` events.

### Inspect the status ConfigMap

The agent writes its sync status to a ConfigMap, one entry per gateway:

```bash
kubectl get cm stoker-status-quickstart -n quickstart -o json | jq '.data | map_values(fromjson)'
```

The output is similar to:

```json
{
  "ignition-gateway-0": {
    "syncStatus": "Synced",
    "syncedCommit": "4d1916038db12e864a8964072ed3f392d94208c6",
    "syncedRef": "main",
    "lastScanResult": "projects=200 config=200",
    "filesChanged": 0,
    "projectsSynced": ["blue"],
    "profileName": "standard"
  }
}
```

The entry is keyed by the pod name, because the pod has no `stoker.io/gateway-name` annotation. If a sync fails, the entry also has an `errorMessage`.

### Verify in Ignition

1. In a separate terminal, forward the gateway port and leave it running:

   ```bash
   kubectl port-forward -n quickstart pod/ignition-gateway-0 8088:8088
   ```

2. Query the gateway API with the example key:

   ```bash
   curl -s -H "X-Ignition-API-Token: ignition-api-key:CYCSdRgW6MHYkeIXhH-BMqo1oaqfTdFi8tXvHJeCKmY" \
     http://localhost:8088/data/api/v1/gateway-info
   ```

   The response reports the gateway name `ignition-blue` and the project `blue`. Both come from the repository, not from the Helm values: the gateway name is set in `config/resources/core/ignition/system-properties/config.json`.

### What happened

The controller resolved `main` to a commit with `git ls-remote` and wrote it to the `stoker-metadata-quickstart` ConfigMap. When the pod was created, the webhook added the `stoker-agent` native sidecar. The agent cloned the repository and copied `projects/` and `config/` into the gateway's data volume before Ignition started. After commissioning, it re-applied the files, called the scan API, and reported back through `stoker-status-quickstart`.

## Explore

### Open the web UI

With the port-forward from the previous step still running, open `http://localhost:8088`. The values file sets `acceptIgnitionEULA` and an edition, so the gateway commissions itself and shows no commissioning wizard.

The gateway name in the header reads `ignition-blue`. To browse the synced project, log in as `admin`. Retrieve the generated password:

```bash
kubectl get secret -n quickstart ignition-gateway-admin-password \
  --template='{{ printf "%s\n" (index .data "gateway-admin-password" | base64decode) }}'
```

### Pin the gateway to a tag

1. Change the ref to the `0.2.0` tag:

   ```bash
   kubectl patch gatewaysync quickstart -n quickstart --type=merge \
     -p '{"spec":{"git":{"ref":"0.2.0"}}}'
   ```

2. Watch the GatewaySync, and press Ctrl+C when `READY` is `True` again:

   ```bash
   kubectl get gs -n quickstart -w
   ```

   The output is similar to:

   ```text
   NAME         REF     GATEWAYS                            READY   STATUS                         AGE
   quickstart   0.2.0   0/1 synced (1 on an older commit)   False   Waiting for gateways to sync   9m
   quickstart   0.2.0   1/1 synced                          True    All gateways synced            9m
   ```

Tag `0.2.0` has the same files as `main`, so the agent moves to the new commit but changes no files: the `SyncCompleted` event reads `0 file(s) changed`. To see a change in Ignition, fork the repository, point `spec.git.repo` at your fork, and push a commit.

## Clean up

1. Delete the gateway and the namespace while the operator is still running, so the operator can remove the GatewaySync finalizer:

   ```bash
   helm uninstall ignition -n quickstart
   kubectl delete namespace quickstart
   ```

2. Remove the operator. Helm doesn't delete CRDs, so delete the GatewaySync CRD yourself:

   ```bash
   helm uninstall stoker -n stoker-system
   kubectl delete namespace stoker-system
   kubectl delete crd gatewaysyncs.stoker.io
   ```

3. If you installed cert-manager only for this tutorial, remove it:

   ```bash
   kubectl delete -f https://github.com/cert-manager/cert-manager/releases/download/v1.17.2/cert-manager.yaml
   ```

4. If you created a kind cluster, delete it:

   ```bash
   kind delete cluster --name stoker-quickstart
   ```

## Next steps

- [Deploy a project from your local Docker stack](https://github.com/knorrlabs/ignition-stack/blob/main/docs/docs/guides/deploy-with-stoker.md) with `ignition-stack`, which generates the GatewaySync, Helm values and API key.
- [Serve multiple gateways from one profile](./guides/multi-gateway.md) with `{{.GatewayName}}` or `{{.Labels.key}}`.
- [Trigger syncs from webhooks](./guides/webhook-sync.md) instead of polling.
- [Set up git authentication](./guides/git-authentication.md) with a token, SSH key or GitHub App for private repositories.
- Read the [GatewaySync reference](./reference/gatewaysync-cr.md) for every field, including polling, profiles and agent settings.
- Read the [Helm values reference](./reference/helm-values.md) for all operator chart settings.
- If something doesn't work, see [Troubleshooting](./reference/troubleshooting.md).
