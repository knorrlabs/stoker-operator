---
sidebar_position: 3
title: Upgrading
description: Move Stoker between versions safely, including the one-time CRD ownership migration, why upgrading the controller does not upgrade the running agents, and the Kubernetes compatibility matrix.
---

# Upgrading

Most Stoker upgrades are a single `helm upgrade`. Three behaviours need explicit steps:

- **The chart manages the `GatewaySync` CRD as a regular resource.** With `crds.enabled=true` (the default), `helm upgrade` applies the CRD schema baked into the target chart version, so there is no manual CRD step. Releases installed from an older chart, which shipped the CRD in `crds/`, need a [one-time ownership migration](#one-time-migration-helm-takes-ownership-of-the-crd) on their first upgrade.
- **Upgrading the controller does not upgrade the running agents.** The `stoker-agent` sidecar is injected at gateway-pod creation, so an already-running gateway keeps its old agent image until its pod is recreated, even after the controller is on the new version and `GatewaySync` reports `Ready`.
- **Each release builds against a specific Kubernetes client version**, which sets the API-server versions it officially supports.

Start with the [routine in-minor upgrade](#routine-in-minor-upgrade-helm). Cross a minor (for example `0.7.x` to `0.8.x`) only after the [pre-flight](#pre-flight-crossing-a-minor). If you run Stoker under ArgoCD, read the [GitOps appendix](#gitops--argocd-appendix) as well.

## Versioning & upgrade policy

Stoker is pre-1.0, so it follows SemVer's rules for major version zero:

- A **minor** bump (`0.6` to `0.7`) may carry breaking changes.
- A **patch** within a minor (`0.6.0` to `0.6.1`) never does. Still skim their CHANGELOG entries.

For a `0.x` package, the common version ranges all resolve to the same window. `^0.6.0`, `~0.6.0`, and `0.6.x` each mean `>=0.6.0 <0.7.0`. Pin to a minor and take patches freely; treat a minor bump as a deliberate, reviewed step.

Breaking changes are flagged in the [CHANGELOG](https://github.com/knorrlabs/stoker-operator/blob/main/CHANGELOG.md) three ways:

- A conventional-commit `!` (for example `feat!:`).
- A `### Removed` section.
- A `### Breaking` section.

Before any upgrade, read every CHANGELOG entry between your current version and the target. The CHANGELOG records *what* changed; this guide gives you the *procedure*.

## Kubernetes version compatibility

Each Stoker release pins a set of Kubernetes client libraries (`client-go`, `controller-runtime`). `client-go` supports an API server within plus-or-minus one minor of its own version, which defines the officially supported skew.

| Stoker version | Kubernetes libraries | Officially supported API server |
| --- | --- | --- |
| `0.5.1` and earlier | pre-1.36 | matches that release's libraries |
| `0.5.2` to `0.8.2` | k8s 1.36 (`controller-runtime 0.24`) | **k8s 1.35 to 1.37** |
| `0.8.3` to `0.8.4` | k8s 1.37 (`controller-runtime 0.24`) | **k8s 1.36 to 1.38** |
| releases after `0.8.4` | k8s 1.37 (`controller-runtime 0.25`) | **k8s 1.36 to 1.38** |

**Guidance for `0.8.3` and later: run the operator on Kubernetes 1.36 or newer.**

:::note Older clusters
The APIs Stoker actually calls are long-stable: CRD `v1`, core pods, `rbac/v1`, and `coordination/v1` leases. A cluster older than the lower bound in the table (1.36 for v0.8.3 and later) may work in practice, but it is outside the officially supported skew, so treat it as unsupported. Separately, native sidecar injection needs Kubernetes **1.29 or later**, where native sidecars (`initContainer` with `restartPolicy: Always`) are on by default.
:::

## Routine in-minor upgrade (Helm)

Use this for any patch bump inside a minor (for example `0.6.0` to `0.6.1`).

1. **Review the CHANGELOG** entries between your current version and the target. For a patch bump you are confirming there are no surprises, not deciding whether to proceed.

2. **Upgrade the release:**

   ```bash
   helm upgrade stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
     -n stoker-system --version <target-version>
   ```

3. **Check the CRD.** With `crds.enabled=true`, step 2 already applied the target version's `GatewaySync` schema, so there is nothing to do. Two cases still need a manual step:

   - **First upgrade from a chart that shipped `crds/`:** Helm refuses to adopt the existing CRD until it carries Helm ownership metadata. See the [one-time migration](#one-time-migration-helm-takes-ownership-of-the-crd).
   - **`crds.enabled=false`:** you manage the CRD out of band, so apply the target version's CRD yourself when the CHANGELOG notes a CRD change:

     ```bash
     kubectl apply --server-side -f \
       https://raw.githubusercontent.com/knorrlabs/stoker-operator/v<target-version>/config/crd/bases/stoker.io_gatewaysyncs.yaml
     ```

4. **Verify the rollout.** Confirm the controller is healthy and every `GatewaySync` returns to `Ready` / synced:

   ```bash
   kubectl get pods -n stoker-system
   kubectl get gs -A
   ```

   See [Troubleshooting](./reference/troubleshooting.md) if a `GatewaySync` does not return to `Ready`.

   A `Ready` `GatewaySync` here confirms the **controller** upgrade only. The agent sidecars in already-running gateways are still on the old version. See [Updating the agent sidecars](#updating-the-agent-sidecars).

## One-time migration: Helm takes ownership of the CRD

Older chart versions shipped the CRD in the Helm-special `crds/` directory, which Helm installs once and never tracks. Current charts render it from `templates/`, so on the first `helm upgrade` from an older release Helm finds an existing CRD it does not own and fails with `invalid ownership metadata`.

Check whether the live CRD is already Helm-owned:

```bash
kubectl get crd gatewaysyncs.stoker.io \
  -o jsonpath='{.metadata.labels.app\.kubernetes\.io/managed-by}{"\n"}'
```

If that prints `Helm`, skip this section. Otherwise pick one of the following.

**Helm 3.17 or newer:** let Helm adopt the CRD during the upgrade.

```bash
helm upgrade stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
  -n stoker-system --version <target-version> --take-ownership
```

**Any Helm version:** add the ownership metadata first, then upgrade normally. Use your release name and namespace:

```bash
kubectl annotate crd gatewaysyncs.stoker.io --overwrite \
  meta.helm.sh/release-name=stoker \
  meta.helm.sh/release-namespace=stoker-system
kubectl label crd gatewaysyncs.stoker.io --overwrite \
  app.kubernetes.io/managed-by=Helm
```

Either way the upgrade then applies the new schema, and later upgrades need no CRD step. Existing `GatewaySync` resources are untouched.

**Keeping the CRD out of Helm.** If a cluster admin, a GitOps repo, or a separate release owns the CRD, set `crds.enabled=false` instead. The chart then renders no CRD, the migration does not apply, and you apply CRD changes yourself (see step 3 above).

:::note Uninstall
`crds.keep=true` (the default) annotates the CRD with `helm.sh/resource-policy: keep`, so `helm uninstall` leaves the CRD, and every `GatewaySync` in the cluster, in place. Delete the CRD by hand only if you mean to delete all of them.
:::

## Updating the agent sidecars

`helm upgrade` (or an ArgoCD sync) rolls the **controller** to the new version. It does **not** touch the `stoker-agent` sidecar in gateway pods that are already running.

The webhook injects the sidecar at pod **creation**, so a running gateway keeps whatever agent image it was admitted with. After the controller upgrade, `GatewaySync` returns to `Ready` and the agents keep syncing config, but they are still the **old agent version**. This matters most when a release changes the agent image: for example `v0.7.0` re-homes the images to `ghcr.io/knorrlabs/...`, but existing gateways keep pulling `ghcr.io/ia-eknorr/stoker-agent` until their pods are recreated.

To roll the agents onto the new version, recreate the gateway pods once the controller is healthy:

```bash
kubectl rollout restart statefulset/<gateway> -n <namespace>
```

With the default `RollingUpdate` strategy, the StatefulSet replaces pods one at a time and waits for each to become `Ready`. If the StatefulSet uses `updateStrategy: OnDelete`, `rollout restart` does not replace pods; delete them one at a time instead, waiting for each to become `Ready` before the next.

If a GatewaySync sets `spec.agent.image`, recreated pods get that image, not the chart's `agentImage`. Update or remove the field to move those gateways to the new agent. A `repository` without a `tag` resolves to `:latest`.

Confirm the new image landed:

```bash
kubectl get pod <gateway-pod> -n <namespace> \
  -o jsonpath='{range .spec.initContainers[?(@.name=="stoker-agent")]}{.image}{end}'
```

Watch that every `GatewaySync` stays `Ready` / synced through the cycle. Until the pods are recreated you are running a new controller against old agents; check the [CHANGELOG](https://github.com/knorrlabs/stoker-operator/blob/main/CHANGELOG.md) for any controller/agent protocol change across the bump, and do not leave the data plane on the old agent longer than necessary.

:::note ArgoCD
`kubectl rollout restart` writes a `restartedAt` annotation into the StatefulSet's pod template, which ArgoCD sees as drift and may revert under `selfHeal`. To recreate gateway pods without changing tracked spec, **delete the pods** (one at a time) instead. The StatefulSet recreates them with the new sidecar injected and ArgoCD stays in sync.
:::

## Pre-flight: crossing a minor

A minor bump (for example `0.7.x` to `0.8.x`) may break things. Run this checklist before you upgrade:

- [ ] **Read the CHANGELOG** for every `!`, `### Removed`, and `### Breaking` entry between your version and the target.
- [ ] **Confirm no removed config keys or annotations are in use.** For example, `0.6.0` removed the `stoker.io/agent-image` pod annotation; pods that still set it are admitted without error, but the annotation is ignored. Move the image into the CR's `spec.agent.image`, or set the chart's `agentImage.repository` and `agentImage.tag`, which the chart writes to the controller's `DEFAULT_AGENT_IMAGE`.
- [ ] **Confirm the CRD will be updated** (see step 3 above): Helm-owned with `crds.enabled=true`, or applied by hand with `crds.enabled=false`.
- [ ] **Confirm the cluster Kubernetes version** is within the new build's [supported skew](#kubernetes-version-compatibility).

Only after every box is checked, run the `helm upgrade` and verify as in the routine flow.

### Worked example: `0.7.x` to `0.8.4`

v0.8.0 changes chart defaults, which the CHANGELOG lists under Breaking Changes:

- `replicaCount` becomes `2`, so the upgrade adds a second controller pod.
- The chart creates a PodDisruptionBudget (`maxUnavailable: 1`) for the controller.
- The controller gets a soft pod anti-affinity rule, so replicas prefer separate nodes.

To keep a single replica, set `replicaCount: 1` and `podDisruptionBudget.enabled: false`. v0.8.3 moves the officially supported API server range to Kubernetes 1.36 to 1.38, so confirm the cluster version first. No release from `0.8.0` to `0.8.4` changes the `GatewaySync` CRD, so step 3 of the routine flow is a no-op.

### Worked example: `0.5.1` to `0.6.1`

A one-minor jump (`0.5` to `0.6`) that is still a clean upgrade. `0.6.0` removed the `stoker.io/agent-image` pod annotation and `0.5.2` raised the Kubernetes baseline to 1.36 libraries, so confirm the cluster is on Kubernetes 1.35 or later first. Neither `0.5.2`, `0.6.0`, nor `0.6.1` changed the `GatewaySync` CRD, so step 3 stays a no-op. After `helm upgrade`, each `GatewaySync` re-resolves its ref and the agents resync.

## GitOps / ArgoCD appendix

This section is deployment-specific. It applies when Stoker's chart is vendored as an **OCI Helm dependency** in a GitOps repo and reconciled by ArgoCD, rather than installed with `helm` directly.

### Bumping a vendored chart

Bumping the dependency version in `Chart.yaml` is not enough on its own. You also have to refresh the lock and the packaged archive:

```bash
helm dependency update    # regenerates Chart.lock and pulls the new .tgz
```

Commit both the updated `Chart.lock` and the new `charts/*.tgz`. If ArgoCD serves a stale render after the commit, bust its manifest cache with **App → Hard Refresh** in the UI.

The CRD is a normal templated resource, so ArgoCD syncs schema changes with the rest of the chart and no manual CRD step is needed. ArgoCD does not use Helm release ownership, so the [one-time migration](#one-time-migration-helm-takes-ownership-of-the-crd) does not apply. ArgoCD also ignores `helm.sh/resource-policy: keep`: deleting the Application with cascade, or pruning after setting `crds.enabled=false`, deletes the CRD and every `GatewaySync`. If the CRD is managed elsewhere, set `crds.enabled=false`.

### Rolling back

With ArgoCD auto-sync and `selfHeal: true`, the **UI rollback button does not work.** It reconciles the app straight back to git `HEAD`, undoing the rollback within the sync interval. Roll back by **reverting the bump commit in git**; ArgoCD then syncs to the reverted state. Neither path needs the `argocd` CLI.

:::caution
A rollback restores the controller and agent images and, with `crds.enabled=true`, the older chart's CRD schema. The API server prunes fields that only exist in the newer schema from `GatewaySync` objects, so if the new version added fields you rely on, plan for that before you revert the bump commit. A CRD you manage with `crds.enabled=false` is not reverted.
:::
