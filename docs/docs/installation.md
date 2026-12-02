---
sidebar_position: 2
title: Installation
description: Install the Stoker operator on your Kubernetes cluster.
---

# Installation

This page covers production installation options for the Stoker operator. For a guided first run that ends with a syncing gateway, use the [Quickstart](./quickstart.md).

## Prerequisites

- Kubernetes 1.36 or later for Stoker v0.8.3 and later (see [Kubernetes version compatibility](./upgrading.md#kubernetes-version-compatibility)). Native sidecars, which Stoker uses for the agent, need Kubernetes 1.29 or later.
- [cert-manager](https://cert-manager.io/) (for webhook TLS), or your own certificate (see [Bring your own webhook certificate](#bring-your-own-webhook-certificate))
- Helm 3.8 or later (required for OCI charts)

## Install cert-manager

Stoker's mutating webhook requires TLS certificates managed by cert-manager. Install a cert-manager release that supports your Kubernetes version (see the [cert-manager supported releases](https://cert-manager.io/docs/releases/)). For example, to install the latest release:

```bash
kubectl apply -f https://github.com/cert-manager/cert-manager/releases/latest/download/cert-manager.yaml
kubectl wait --for=condition=Available deployment --all -n cert-manager --timeout=120s
```

## Install the operator

1. Install the chart:

   ```bash
   helm install stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
     -n stoker-system --create-namespace
   ```

   To set options at install time, add `--set` flags or `-f values.yaml`. See [Helm Values](./reference/helm-values.md).

2. Verify the controller pods:

   ```bash
   kubectl get pods -n stoker-system
   ```

   You see two pods named `stoker-stoker-operator-controller-manager-<hash>`, each `1/1` and `Running`. One holds the leader lock; both serve the injection webhook.

## Bring your own webhook certificate

To run without cert-manager, create a TLS Secret in the release namespace whose certificate is valid for `<fullname>-webhook-service.<namespace>.svc` (for the install above, `stoker-stoker-operator-webhook-service.stoker-system.svc`), then pass the Secret name and the base64-encoded CA that signed it:

```bash
kubectl create secret tls stoker-webhook-tls -n stoker-system \
  --cert=tls.crt --key=tls.key

helm install stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
  -n stoker-system --create-namespace \
  --set certManager.enabled=false \
  --set webhook.certSecretName=stoker-webhook-tls \
  --set webhook.caBundle="$(base64 -w0 < ca.crt)"
```

The chart mounts the Secret into the controller and sets `caBundle` on the MutatingWebhookConfiguration. If either value is missing, the render fails. You are responsible for rotating the certificate and updating `webhook.caBundle` when the CA changes.

## Configure sidecar injection

Sidecar injection is enabled by default in all namespaces except `kube-system` and `kube-node-lease`. Any pod with the annotation `stoker.io/inject: "true"` receives the agent sidecar; no namespace label is needed.

For regulated environments that require explicit namespace opt-in (for example, IEC 62443 zone boundaries), require the namespace label:

1. Enable the label requirement. Keep your installed chart version and existing values:

   ```bash
   helm upgrade stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
     -n stoker-system --version <installed-version> --reuse-values \
     --set webhook.namespaceSelector.requireLabel=true
   ```

2. Label each namespace where injection is allowed:

   ```bash
   kubectl label namespace <your-namespace> stoker.io/injection=enabled
   ```

### Create the GatewaySync before the gateway pods

Create the GatewaySync in a namespace before you create gateway pods there. The webhook rejects a pod that has `stoker.io/inject: "true"` when:

- The namespace has no GatewaySync.
- The namespace has more than one GatewaySync and the pod has no `stoker.io/cr-name` annotation.
- The named GatewaySync does not exist or is paused (`spec.paused: true`).
- The `stoker.io/profile` annotation names a profile that the GatewaySync does not define.

See [Mutating webhook](./overview/architecture.md#mutating-webhook) for details.

## Agent RBAC

The agent sidecar needs to read the metadata ConfigMap and its GatewaySync, write the status ConfigMap, read its own pod, and create events. By default, the controller creates a `RoleBinding` named `stoker-agent-<crName>` in each namespace where a GatewaySync exists. It binds the gateway pods' ServiceAccounts to the `stoker-agent` ClusterRole and is deleted with the GatewaySync. No manual RBAC setup is needed.

To manage agent RBAC externally (for example, in GitOps-managed environments):

1. Disable auto-binding:

   ```bash
   helm upgrade stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
     -n stoker-system --version <installed-version> --reuse-values \
     --set rbac.autoBindAgent.enabled=false
   ```

2. Create a RoleBinding in each namespace where gateways run:

   ```bash
   kubectl create rolebinding stoker-agent -n <your-namespace> \
     --clusterrole=stoker-agent \
     --serviceaccount=<your-namespace>:<service-account>
   ```

:::tip
The default service account name for the [Ignition Helm chart](https://charts.ia.io) is `ignition`.
:::

## Upgrading

```bash
helm upgrade stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
  -n stoker-system --version <target-version>
```

:::note The CRD is upgraded with the chart
The chart renders the `GatewaySync` CRD from its templates (`crds.enabled=true`), so `helm upgrade` keeps it current. A release installed from an older chart, which shipped the CRD in `crds/`, needs a [one-time ownership migration](./upgrading.md#one-time-migration-helm-takes-ownership-of-the-crd) on its first upgrade: add `--take-ownership` (Helm 3.17+) or label and annotate the CRD first. Set `crds.enabled=false` to manage the CRD out of band.
:::

See the [Upgrading guide](./upgrading.md) for the full procedure: the version policy, the Kubernetes compatibility matrix, the CRD migration, and GitOps / ArgoCD specifics.

## Uninstalling

1. Delete every GatewaySync while the controller is still running, so the controller can remove its finalizer and clean up owned resources:

   ```bash
   kubectl delete gatewaysyncs --all -A
   ```

2. Uninstall the release:

   ```bash
   helm uninstall stoker -n stoker-system
   ```

3. Delete the CRD, which Helm does not remove:

   ```bash
   kubectl delete crd gatewaysyncs.stoker.io
   ```

4. Delete the namespace:

   ```bash
   kubectl delete namespace stoker-system
   ```

:::caution
If you uninstall the operator while GatewaySyncs still exist, their `stoker.io/finalizer` blocks deletion until you remove it by hand. After uninstall, running agents keep their last synced files but receive no new commits, and gateway pods created afterwards start without an agent.
:::

With `crds.keep=true` (the default), `helm uninstall` leaves the `GatewaySync` CRD and all `GatewaySync` resources in place. To remove them as well, delete the CRD, which deletes every `GatewaySync` in the cluster:

```bash
kubectl delete crd gatewaysyncs.stoker.io
```

## Configuration

See [Helm Values](./reference/helm-values.md) for all configurable chart values.
