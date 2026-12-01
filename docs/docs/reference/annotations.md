---
sidebar_position: 3
title: Annotations & Labels
description: Complete reference for all Stoker annotations and labels.
---

# Annotations & Labels Reference

Stoker uses annotations and labels to control sidecar injection, gateway discovery, and sync behavior. This page documents every annotation and label recognized by the system.

## Pod annotations (set by users)

These annotations are set on gateway pods, typically via `podAnnotations` in the Ignition Helm chart.

| Annotation | Value | Required | Description |
|------------|-------|----------|-------------|
| `stoker.io/inject` | `"true"` | Yes | Triggers sidecar injection by the mutating webhook. The value must be exactly `true`, in lowercase; any other value is ignored. The webhook reads it only when the pod is created, so adding it to a running pod has no effect. |
| `stoker.io/cr-name` | string | No | Name of the GatewaySync CR to sync from. If unset and exactly one CR exists in the namespace, the webhook uses that CR and writes this annotation onto the pod. If none or several exist, the webhook rejects the pod. |
| `stoker.io/profile` | string | No | Sync profile name from `spec.sync.profiles`. If it names a profile that doesn't exist, the webhook rejects the pod. If unset, the agent uses the profile named `default`, and the sync fails if there is none. |
| `stoker.io/gateway-name` | string | No | Gateway identity. The agent uses it for `{{.GatewayName}}` in templates and as its key in the status ConfigMap. If unset, the agent uses the **pod name** (for example `ignition-gateway-0`). Only `status.discoveredGateways[].name` falls back to the `app.kubernetes.io/name` label, then the pod name. Set this annotation whenever a profile uses `{{.GatewayName}}`. |

**Example:**

```yaml
podAnnotations:
  stoker.io/inject: "true"
  stoker.io/cr-name: my-sync
  stoker.io/profile: standard
```

:::tip
Use `--set-string`, not `--set`, when you pass annotation values through Helm, so `"true"` stays a string instead of becoming a boolean:

```bash
helm upgrade --install ignition inductiveautomation/ignition \
  --set-string 'podAnnotations.stoker\.io/inject=true'
```
:::

## Namespace labels

| Label | Value | Description |
|-------|-------|-------------|
| `stoker.io/injection` | `enabled` | Marks the namespace for sidecar injection. Required only when `webhook.namespaceSelector.requireLabel` is `true`. |

```bash
kubectl label namespace my-namespace stoker.io/injection=enabled
```

With the default Helm values, the webhook intercepts pod creation in every namespace except `kube-system` and `kube-node-lease`, and no namespace label is needed.

## CR annotations (set by webhook receiver)

The webhook receiver sets these annotations on GatewaySync CRs. Don't set them yourself.

| Annotation | Value | Description |
|------------|-------|-------------|
| `stoker.io/requested-ref` | string | Git ref requested by the last webhook payload. Acts as a fast-path override of `spec.git.ref`: the controller uses this value immediately without waiting for ArgoCD to sync. Automatically cleared once `spec.git.ref` catches up (with `v`-prefix normalization). |
| `stoker.io/requested-at` | RFC 3339 timestamp in UTC with nanoseconds, for example `2026-11-30T14:05:09.123456789Z` | When the webhook request was received. Since the release after v0.8.4, it is refreshed on every request, including one that repeats the current ref, so the controller re-resolves a branch whose commit has moved. In v0.8.4 and earlier, a request that repeats the current ref doesn't re-resolve the branch. |
| `stoker.io/requested-by` | `"github"`, `"github-push"`, `"argocd"`, `"kargo"`, or `"generic"` | Source format detected from the payload |

These annotations trigger an immediate reconciliation via the controller's predicate filter. The `requested-ref` annotation is self-cleaning: once `spec.git.ref` is updated (typically by ArgoCD syncing the values change), the controller removes the annotation so it doesn't permanently override the spec. Leaving it in place would pin the controller to a stale ref if a future webhook never fires. The comparison strips a leading `v` from both sides so a git tag like `v2.2.3` matches a `spec.git.ref` value of `2.2.3`, and ignores a `refs/heads/` or `refs/tags/` prefix. Only `requested-ref` is removed; `requested-at` and `requested-by` stay as a record of the last request.

## Pod labels and annotations (set by the webhook)

The mutating webhook adds these to gateway pods at injection time. Don't set them yourself.

| Key | Type | Value | Description |
|-----|------|-------|-------------|
| `stoker.io/agent` | Label | `"true"` | Added to every pod that receives a `stoker-agent` sidecar. The PodMonitor selects pods for metrics scraping with this label, because label selectors can't match annotations. |
| `stoker.io/injected` | Annotation | `"true"` | Records a successful sidecar injection. |

## Annotations and labels on owned resources

| Key | Type | Value | Set on | Description |
|-----|------|-------|--------|-------------|
| `stoker.io/cr-name` | Label | CR name | ConfigMaps, Secrets | Identifies the parent GatewaySync CR |
| `app.kubernetes.io/managed-by` | Label | `stoker-controller` or `stoker-agent` | ConfigMaps, Secrets | `stoker-controller` on the metadata ConfigMap and the GitHub App token Secret; `stoker-agent` on the status ConfigMap |
| `stoker.io/gatewaysync` | Label | CR name | RoleBindings | Set on the auto-created agent RoleBinding `stoker-agent-<crName>`. The value is the GatewaySync CR that the binding serves. |
| `stoker.io/secret-type` | Annotation | `"github-app-token"` | Secrets | Marks controller-managed Secrets with their purpose |

## Agent image resolution order

The agent sidecar image is resolved using a two-tier fallback:

1. CR field `spec.agent.image` (highest priority). If `repository` is set without `tag`, the tag defaults to `latest`.
2. Environment variable `DEFAULT_AGENT_IMAGE` (set by Helm chart)
