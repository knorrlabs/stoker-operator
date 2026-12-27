---
sidebar_position: 2
title: Architecture
description: Controller, webhook, and agent architecture overview.
---

# Architecture

This page explains how Stoker's components work together. It is for operators who need to reason about behaviour and failure modes. To get started, see the [Quickstart](../quickstart.md); for term definitions, see [Concepts](./concepts.md).

Stoker uses a **controller + agent sidecar** architecture. The controller runs as a Deployment, and each gateway pod gets an agent sidecar injected automatically. There is no shared storage; all communication flows through ConfigMaps.

## Components

Stoker has three components that run inside the controller manager pod, plus the agent sidecar that is injected into each gateway pod:

```mermaid
flowchart LR
    subgraph stoker-system
        CTRL[Controller]
        WH[Mutating Webhook]
        RX[Webhook Receiver]
    end

    subgraph Each Gateway Pod
        AG[Agent Sidecar]
        GW[Ignition Gateway]
    end

    CTRL -. "ConfigMaps" .-> AG
    AG -. "ConfigMaps" .-> CTRL
    WH -- "injects on pod create" --> AG
```

### Controller

The controller reconciles `GatewaySync` custom resources. On each reconciliation it:

1. **Resolves the Git ref:** calls `git ls-remote` to translate a branch or tag name to a commit SHA. This requires no clone and no persistent storage.
2. **Discovers gateway pods:** finds running pods in the same namespace whose `stoker.io/cr-name` annotation matches this CR.
3. **Writes the metadata ConfigMap:** writes the resolved ref, commit, auth type, gateway port and TLS setting, and resolved profiles to `stoker-metadata-{crName}`.
4. **Aggregates status:** reads the `stoker-status-{crName}` ConfigMap written by agents and surfaces per-gateway sync status on the CR.

When `rbac.autoBindAgent.enabled` is true (default), the controller also creates a `RoleBinding` named `stoker-agent-{crName}` in the CR's namespace. It binds the gateway pods' ServiceAccounts to the `stoker-agent` ClusterRole. The binding has an `ownerReference` to the GatewaySync CR, so Kubernetes garbage-collects it when you delete the CR.

The controller uses a custom predicate that triggers reconciliation on spec generation changes _or_ annotation changes (used by the webhook receiver to request immediate syncs). The controller also reconciles when a gateway pod changes, when an agent writes its status ConfigMap, and on the polling interval (`spec.polling.interval`, default `60s`). Since v0.9.1, a status ConfigMap write triggers a reconcile immediately; in v0.8.4 and earlier, the CR status updates on the next poll.

### Mutating webhook

The webhook intercepts pod creation and injects the agent as a **native sidecar**: an init container with `restartPolicy: Always`. Native sidecars need Kubernetes 1.29 or later, where they are on by default; Stoker itself is supported on Kubernetes 1.36 or later (see [Kubernetes version compatibility](../upgrading.md#kubernetes-version-compatibility)).

The webhook injects the agent into a pod that has the annotation `stoker.io/inject: "true"`. It then resolves the GatewaySync from the pod's `stoker.io/cr-name` annotation. If that annotation is unset and the namespace has exactly one GatewaySync, the webhook writes that CR's name into the annotation.

:::warning The webhook can reject gateway pods
The webhook **rejects the pod** (it does not only skip injection) when any of these is true:

- The namespace has no GatewaySync.
- The namespace has more than one GatewaySync and the pod has no `stoker.io/cr-name` annotation.
- The named GatewaySync does not exist.
- The GatewaySync has `spec.paused: true`.
- The `stoker.io/profile` annotation names a profile that the CR does not define.

Create the GatewaySync before you create the gateway pods. While a GatewaySync is paused, its gateway pods cannot be recreated.
:::

Optionally, you can require the `stoker.io/injection=enabled` namespace label by setting `webhook.namespaceSelector.requireLabel=true` in the Helm values. This is useful for regulated environments that need explicit namespace opt-in.

The webhook picks the agent image from the CR's `spec.agent.image` (the tag defaults to `latest` if you set only `repository`). Otherwise it uses the controller's `DEFAULT_AGENT_IMAGE` environment variable, which the chart sets from `agentImage.repository` and `agentImage.tag`.

### Sync agent

The agent runs as a sidecar inside each gateway pod. It mounts the gateway's data volume, which must be named `ignition-data` or `data` (the Ignition Helm chart's PVC), at the same path the gateway container uses. If no container mounts that volume, the agent mounts it at `/ignition-data`. This page calls that path the data directory.

The agent operates on a poll loop:

```mermaid
flowchart LR
    A[Read metadata\nConfigMap] --> B[Clone/fetch\nrepo]
    B --> C[Build plan\n& stage files]
    C --> D[Merge to\nlive dir]
    D --> E[Scan\nIgnition API]
    E --> F[Write status\nConfigMap]
```

1. **Read:** reads the metadata ConfigMap to get the current ref, commit, mappings, and profile config.
2. **Clone:** clones the repo to a local emptyDir at `/repo`.
3. **Build plan & stage:** resolves template variables, computes file changes, and copies files to `<data directory>/.sync-staging/`.
4. **Merge:** moves staged files into the live data directory.
5. **Clean:** deletes files that an earlier sync wrote and that are no longer in Git. Only files under a mapping's destination are considered, and paths that match `excludePatterns` or `**/.resources/**` are skipped. The agent records each sync's files in `<data directory>/.stoker-sync-manifest.json`, so files that Ignition writes itself, such as `config/local/` and `valueStore.idb`, are never deleted.
6. **Scan:** calls the Ignition REST API (`POST /data/api/v1/scan/projects`, then `/data/api/v1/scan/config`) so the gateway reloads without a restart.
7. **Report:** writes sync results (commit, files changed, scan result, errors) to the status ConfigMap.

:::note First sync after upgrading to v0.9.1 or later
The first sync records the file list and deletes nothing. Files removed from Git before that sync stay on the gateway; delete them once by hand.
:::

**Commit detection** is dual-track: the agent polls the metadata ConfigMap every 3 seconds, independent of `syncPeriod`, so it detects a new commit within 3 seconds of the controller writing it. `syncPeriod` drives a separate fallback timer that fires even when the ConfigMap has not changed.

**Initial sync:** the agent's startup probe holds the gateway container until the first sync finishes, even if that sync fails. The first cycle skips the scan step and attempts a health check instead, which is expected to fail because the gateway has not started yet. The agent writes status `Pending`. Status advances to `Synced` after the post-commission re-sync completes.

#### Post-commission re-sync

When deployed as a native sidecar, the agent syncs files before the gateway container starts. Ignition's commissioning process (first boot) overwrites config resources, including `security-properties`, with factory defaults. To restore Git-sourced config after commissioning, the agent checks the gateway TCP port every 5 seconds. It uses a raw port check rather than the authenticated health endpoint, because commissioning may overwrite the security settings that grant API token access. Once the port responds, the agent runs a second full sync and scan cycle. This restores any config that commissioning overwrote and usually loads it without a restart. The exception is a gateway whose synced `security-properties` grant the API key its access: commissioning reset those permissions, so the scan fails with HTTP 403 until the gateway restarts. See [The API key gets HTTP 403](../reference/troubleshooting.md#the-api-key-gets-http-403). The `Pending` status from the initial sync clears at this point.

#### Three-layer architecture

The agent is split into three layers to keep concerns separate:

| Layer | Package | Aware of |
|-------|---------|----------|
| **Sync engine** | `internal/syncengine` | File operations only: takes a plan, copies files |
| **Agent orchestrator** | `internal/agent` | Kubernetes (reads ConfigMaps, writes status, emits events) |
| **Ignition client** | `internal/ignition` | Ignition API (scan endpoints, health check, designer sessions) |

The sync engine is intentionally Kubernetes-unaware and Ignition-unaware, which makes it testable in isolation.

## Communication via ConfigMaps

The controller and agents never communicate directly. All state flows through two ConfigMaps per CR:

| ConfigMap | Writer | Reader | Contents |
|-----------|--------|--------|----------|
| `stoker-metadata-{crName}` | Controller | Agent | Git URL, resolved commit, ref, auth type, paused flag, gateway port and TLS, resolved profiles (mappings, excludes, vars) |
| `stoker-status-{crName}` | Agent | Controller | Per-gateway sync status, synced commit and ref, files changed, projects synced, scan result, errors, agent version, dry-run diff counts |

This design means no shared PVC is needed. The agent needs only the gateway's data volume (named `ignition-data` or `data`).

## Webhook receiver

The controller can optionally run an HTTP server on port 9444 that accepts webhooks. The receiver is **disabled by default**. Enable it with `webhookReceiver.enabled: true` in the Helm values.

```
POST /webhook/{namespace}/{crName}
```

The receiver auto-detects the payload format (GitHub release, ArgoCD, Kargo, or generic `{"ref": "..."}`). It also accepts GitHub push events for the branch the GatewaySync tracks, and ignores pushes to other branches. It then sets the `stoker.io/requested-ref`, `stoker.io/requested-at`, and `stoker.io/requested-by` annotations on the GatewaySync. The controller's reconciliation predicate picks up the annotation change and triggers an immediate sync.

Since v0.9.1, the receiver refreshes `stoker.io/requested-at` on every request, so a webhook that repeats the current branch name still makes the controller re-resolve the branch. In v0.8.4 and earlier, a repeated ref does not trigger a new resolve.

You can authenticate requests with an HMAC signature (`X-Hub-Signature-256`), a bearer token (`Authorization: Bearer`), or either one when both are configured.

The receiver runs on every controller replica (`NeedLeaderElection()` returns `false`), so the Service load-balances across all pods and no webhook is dropped if it reaches a non-leader pod.

## Next steps

- [Quickstart](../quickstart.md): get started with a working example
- [Git Authentication](../guides/git-authentication.md): set up auth for private repos
- [Monitoring](../guides/monitoring.md): Prometheus metrics and Grafana dashboards
- [GatewaySync CR Reference](../reference/gatewaysync-cr.md): full spec reference
