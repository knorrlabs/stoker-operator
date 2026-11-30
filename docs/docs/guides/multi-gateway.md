---
sidebar_position: 2
title: Multi-Gateway Profiles
description: Route different gateways to different paths in the same repository.
---

# Multi-Gateway Profiles

This guide shows how to route each gateway to its own files from one repository. When you manage several Ignition gateways, you usually want each gateway to sync a different subset of the same repository. Stoker provides template variables and named profiles to do this without duplicating configuration.

## Before you begin

- Stoker is installed, and the gateway namespace is labelled `stoker.io/injection=enabled`.
- Each gateway pod has `stoker.io/inject: "true"` and, if you use `{{.GatewayName}}`, a `stoker.io/gateway-name` annotation.
- Your repository has a directory per gateway, site or role.

:::note Mapping `config/`
A `config/` destination is safe to map. Orphan cleanup deletes only files that an earlier sync wrote and that are no longer in Git, so state Ignition writes itself, such as `config/local/` and `config/ignition/tags/valueStore.idb`, is left alone. Files that come from Git are overwritten on every sync. See [Mappings](../reference/gatewaysync-cr.md#mappings) for details.
:::

## Steps

1. Annotate each gateway pod, for example through the Ignition chart's `podAnnotations`:

   ```yaml
   podAnnotations:
     stoker.io/inject: "true"
     stoker.io/cr-name: my-sync
     stoker.io/gateway-name: ignition-blue
     stoker.io/profile: standard
   ```

2. Write a profile that uses a routing variable, as described in the sections below.

3. Apply the `GatewaySync` CR and recreate the gateway pods so the webhook injects the sidecar.

4. Verify that every gateway synced with the expected profile:

   ```bash
   kubectl get gs my-sync
   kubectl get gs my-sync -o jsonpath='{.status.discoveredGateways[*].profile}'
   ```

   The `GATEWAYS` column shows `N/N synced`, and the second command lists each gateway's profile.

## Gateway name routing

Use `{{.GatewayName}}` to route each gateway to its own directory based on its identity. The gateway name is the value of the `stoker.io/gateway-name` pod annotation. If the annotation is not set, it is the pod name (for example `ignition-0`). Set the annotation on each gateway.

```yaml
spec:
  sync:
    profiles:
      standard:
        mappings:
          - source: "services/{{.GatewayName}}/projects/"
            destination: "projects/"
            type: dir
            required: true
          - source: "services/{{.GatewayName}}/config/"
            destination: "config/"
            type: dir
```

A gateway named `ignition-blue` syncs from `services/ignition-blue/`, while `ignition-red` syncs from `services/ignition-red/`: same profile, different files. If a gateway's directory does not exist, the `required: true` mapping fails the sync. Since the release after v0.8.4, the optional `config/` mapping is then skipped without an error; in v0.8.4 and earlier, it fails the sync.

## Label-based routing

Use `{{.Labels.key}}` to route based on any Kubernetes label on the gateway pod. This is useful when gateway names don't match your repository layout.

```yaml
spec:
  sync:
    profiles:
      standard:
        mappings:
          - source: "sites/{{.Labels.site}}/projects/"
            destination: "projects/"
            type: dir
            required: true
          - source: "sites/{{.Labels.site}}/config/"
            destination: "config/"
            type: dir
```

Set the label on the gateway pod (typically through the Helm chart's `podLabels`):

```yaml
# Ignition Helm values
podLabels:
  site: factory-north
```

This gateway now syncs from `sites/factory-north/`.

:::warning Label key naming
`key` in `{{.Labels.key}}` must be a **valid identifier**: letters, digits, and underscores only. Dashes cause a template parse error, and dots cause a lookup error at sync time.

| Expression | Result |
|---|---|
| `{{.Labels.site}}` | ✅ |
| `{{.Labels.factoryZone}}` | ✅ |
| `{{.Labels.my-label}}` | ❌ parse error |
| `{{.Labels.app.kubernetes.io}}` | ❌ sync error: `map has no entry for key "app"` |

For labels whose keys contain dots or slashes, such as `app.kubernetes.io/instance`, use `{{index .Labels "app.kubernetes.io/instance"}}`.
:::

## Custom variables

Use `{{.Vars.key}}` with profile-level `vars` for values that don't map to Kubernetes labels or names:

```yaml
spec:
  sync:
    profiles:
      standard:
        vars:
          region: us-east       # the value can contain dashes; the key cannot
          tier: production
        mappings:
          - source: "{{.Vars.region}}/{{.Vars.tier}}/projects/"
            destination: "projects/"
            type: dir
```

:::warning Var key naming
Var keys follow the same identifier constraint as label keys: **letters, digits, and underscores only; no dashes**. The API server accepts the CR, but the controller sets `ProfilesValid=False` and `Ready=False` and names the bad key in the condition message. Check `kubectl get gs` after you apply.

| Key | Result |
|---|---|
| `region`, `siteNumber`, `projectName` | ✅ |
| `my-var`, `site.name` | ❌ `ProfilesValid=False` |

To use a value that contains dashes (for example a project name), store it in a var with a valid key:
```yaml
vars:
  projectName: "public-demo"    # stored with valid key; value can contain anything
```
Then reference it as `{{.Vars.projectName}}`. To combine it with a replica ordinal: `"{{.Vars.projectName}}-{{.PodOrdinal}}"`.
:::

## Multiple named profiles

When gateways need fundamentally different mappings (not only different paths), use separate named profiles:

```yaml
spec:
  sync:
    profiles:
      full:
        mappings:
          - source: "projects/"
            destination: "projects/"
            type: dir
          - source: "config/"
            destination: "config/"
            type: dir
          - source: "themes/"
            destination: "themes/"
            type: dir
      config-only:
        mappings:
          - source: "config/"
            destination: "config/"
            type: dir
```

Assign profiles to gateways with the `stoker.io/profile` pod annotation:

```yaml
# Full gateway
podAnnotations:
  stoker.io/inject: "true"
  stoker.io/cr-name: my-sync
  stoker.io/profile: full

# Config-only gateway
podAnnotations:
  stoker.io/inject: "true"
  stoker.io/cr-name: my-sync
  stoker.io/profile: config-only
```

The webhook rejects a pod whose `stoker.io/profile` names a profile that does not exist in the CR. A pod without the annotation uses the profile named `default`; if there is none, the gateway reports `Error`. The webhook reads the profile when the pod is created, so to move a gateway to another profile, change the annotation and recreate the pod.

## Shared config with per-gateway overrides

Combine techniques: use one mapping for shared files and another with template variables for per-gateway files. Mappings are staged top to bottom, so a file from a later mapping replaces the same file from an earlier one. Cleanup then runs once against the combined result: a file under `config/` is kept if any mapping supplies it.

```yaml
spec:
  sync:
    profiles:
      standard:
        mappings:
          # Shared config for all gateways
          - source: "shared/config/"
            destination: "config/"
            type: dir
          # Per-gateway project files
          - source: "services/{{.GatewayName}}/projects/"
            destination: "projects/"
            type: dir
            required: true
          # Per-gateway config overrides (overlays shared)
          - source: "services/{{.GatewayName}}/config/"
            destination: "config/"
            type: dir
```

## Defaults inheritance

Use `spec.sync.defaults` to set baseline values that all profiles inherit. Profiles only need to specify fields they want to override:

```yaml
spec:
  sync:
    defaults:
      syncPeriod: 30
      designerSessionPolicy: proceed
    profiles:
      production:
        mappings:
          - source: "services/{{.GatewayName}}/projects/"
            destination: "projects/"
            type: dir
        # Inherits syncPeriod: 30 and excludePatterns from defaults
        designerSessionPolicy: wait  # Override: wait for designers in production
      development:
        mappings:
          - source: "services/{{.GatewayName}}/projects/"
            destination: "projects/"
            type: dir
        syncPeriod: 10  # Override: shorter fallback check for dev
        # Inherits designerSessionPolicy: proceed from defaults
```

Profile `excludePatterns` add to the defaults rather than replace them. Setting `spec.sync.defaults.excludePatterns` replaces the CRD's default list, but the agent always excludes `.git`, `.gitkeep` and `.resources` paths. `syncPeriod` is a fallback check: new commits reach the agent within about 3 seconds regardless.

## Available template variables

| Variable | Source | Example value |
|----------|--------|---------------|
| `{{.GatewayName}}` | `stoker.io/gateway-name` annotation, else the pod name | `ignition-blue` |
| `{{.PodName}}` | Kubernetes pod name | `my-gateway-0` |
| `{{.PodOrdinal}}` | StatefulSet replica index: from the `apps.kubernetes.io/pod-index` label (K8s 1.27+), with a fallback to a numeric pod-name suffix; usually `0` for other pods | `0`, `1`, `2` |
| `{{.Labels.key}}` | Any pod label; key must be a valid identifier (no dashes) | `factory-north` |
| `{{.Vars.key}}` | Profile or defaults `vars` map; key must be a valid identifier (no dashes) | `us-east` |
| `{{.CRName}}` | GatewaySync CR name | `my-sync` |
| `{{.Namespace}}` | Pod namespace | `production` |
| `{{.Ref}}` | Ref as written in `spec.git.ref` | `main` |
| `{{.Commit}}` | Full commit SHA | `4d19160...` |

See the [template variables reference](../reference/gatewaysync-cr.md#template-variables) for the full variable list and identifier naming rules.

## Next steps

- [GatewaySync CR Reference](../reference/gatewaysync-cr.md#template-variables): full template variable reference
- [Webhook Sync](./webhook-sync.md): trigger instant syncs on push events
