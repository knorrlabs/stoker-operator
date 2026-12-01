---
sidebar_position: 3
title: Content Templating
description: Resolve gateway-specific values inside synced file contents at sync time.
---

# Content Templating

Use content templating to give each gateway its own values inside a shared file. The agent resolves Go template variables **inside file contents** as files are staged, without modifying source files in Git. This solves the most common multi-site problem: each gateway needs slightly different configuration (system name, remote gateway URLs, historian settings), but maintaining one file per gateway in Git does not scale.

## Before you begin

- A `GatewaySync` CR with a working profile, and at least one gateway pod with the `stoker-agent` sidecar.
- The `stoker.io/gateway-name` annotation set on each gateway pod if you use `{{.GatewayName}}`. Without it, `{{.GatewayName}}` is the pod name.
- The source file committed to Git with `{{...}}` placeholders.

## How it works

Add `template: true` to any mapping. The agent copies the file from the repository into staging, then rewrites it in place by executing it as a Go template before writing it to `/ignition-data`.

```yaml
spec:
  sync:
    profiles:
      default:
        mappings:
          - source: "config/system-properties/config.json"
            destination: "config/resources/core/ignition/system-properties/config.json"
            type: file
            template: true   # <-- enable content templating
```

Every file in the mapping that contains `{{` is rendered before it is written to the gateway. Files without template syntax are copied as-is.

:::warning
The agent manages each destination completely. After every sync, it deletes any file under a directory mapping's destination that is not in Git. This is why the examples on this page map `system-properties/config.json` as a single file (`type: file`): a directory mapping would also manage files Ignition writes in that directory. The same applies to every destination in this guide, including `projects` (projects created in the Designer but not committed are deleted). See [Mappings](../reference/gatewaysync-cr.md#mappings) for the deletion scope and how to protect paths with `excludePatterns`.
:::

### Template syntax rules

- Every file in a `template: true` mapping that contains `{{` is executed as a template. If a file needs a literal `{{`, write it as `{{"{{"}}`.
- Only Go's built-in template functions are available, such as `printf`, `index`, `eq` and `if`. Sprig-style functions such as `default` or `upper` are not available.
- A reference to a missing `vars` key or pod label fails the sync. Use `{{index .Labels "key"}}` to get an empty string instead.

## Available template variables

| Variable | Example | Description |
|----------|---------|-------------|
| `{{.GatewayName}}` | `ignition-site1` | `stoker.io/gateway-name` pod annotation; the pod name if the annotation is not set |
| `{{.PodName}}` | `ignition-0` | Kubernetes pod name (useful for StatefulSet replicas) |
| `{{.PodOrdinal}}` | `0` | StatefulSet replica index (from the `apps.kubernetes.io/pod-index` label, with a fallback to a numeric pod-name suffix; usually `0` for non-StatefulSet pods) |
| `{{.Namespace}}` | `production` | Kubernetes namespace of the gateway pod |
| `{{.CRName}}` | `site1-sync` | Name of the GatewaySync CR |
| `{{.Ref}}` | `main` | Git ref being synced, as written in `spec.git.ref` (or the webhook-requested ref) |
| `{{.Commit}}` | `4d19160e9b2c...` | Full 40-character commit SHA |
| `{{.Labels.key}}` | `factory-north` | Any pod label |
| `{{.Vars.key}}` | `production` | Profile-level or default-level variable |

## Set a unique systemName per gateway

Each Ignition gateway needs a unique `systemName` in `config/resources/core/ignition/system-properties/config.json`. Without content templating, you need one file per gateway in Git:

```
config/
  system-properties/
    site1/config.json   # {"systemName": "site1-gw1"}
    site2/config.json   # {"systemName": "site2-gw1"}
    ...                 # 20 near-identical files
```

With content templating, one file in Git handles all gateways:

1. Commit one templated file:

   ```json title="config/system-properties/config.json"
   {
     "systemName": "{{.GatewayName}}"
   }
   ```

   Keep the other fields of the gateway's `system-properties/config.json` in this file too: the agent replaces the whole file on the gateway.

2. Add a file mapping with `template: true`:

   ```yaml
   spec:
     sync:
       profiles:
         default:
           mappings:
             - source: "config/system-properties/config.json"
               destination: "config/resources/core/ignition/system-properties/config.json"
               type: file
               template: true
   ```

3. Set `stoker.io/gateway-name` on each gateway pod, for example through the Ignition chart's `podAnnotations`. Without it, `systemName` becomes the pod name.

4. Apply the CR and verify the result:

   ```bash
   kubectl get gs <name>
   kubectl exec <pod> -c stoker-agent -- \
     cat /ignition-data/config/resources/core/ignition/system-properties/config.json
   ```

   The `READY` column shows `True`, and `systemName` in the file is the gateway's name.

## Use `vars` for environment-specific values

Combine `template: true` with `vars` to inject deployment-mode or region-specific values.

### vars in defaults (shared across all profiles)

```yaml
spec:
  sync:
    defaults:
      vars:
        region: "us-east-1"
        environment: "production"
    profiles:
      frontend:
        vars:
          deploymentMode: "frontend"   # adds a key that defaults does not define
        mappings:
          - source: "config/system-properties/config.json"
            destination: "config/resources/core/ignition/system-properties/config.json"
            type: file
            template: true
      backend:
        vars:
          deploymentMode: "backend"
        mappings:
          - source: "config/system-properties/config.json"
            destination: "config/resources/core/ignition/system-properties/config.json"
            type: file
            template: true
```

The file `config/system-properties/config.json` can now reference both profile-level and default-level vars:

```json
{
  "systemName": "{{.GatewayName}}-{{.Vars.deploymentMode}}",
  "region": "{{.Vars.region}}",
  "environment": "{{.Vars.environment}}"
}
```

**Merge semantics:** Profile `vars` override default `vars` per key. Keys in defaults but not in the profile are inherited; keys in the profile override the default value.

## StatefulSet replica identity with `{{.PodName}}`

For StatefulSets with multiple replicas, each pod needs a unique system name. Use `{{.PodName}}`, which resolves to the pod's Kubernetes name (for example `ignition-0`, `ignition-1`):

```json title="config/system-properties/config.json"
{
  "systemName": "{{.PodName}}"
}
```

For StatefulSets, `{{.PodName}}` is the pod name, such as `ignition-0`, which the agent reads through the downward API. This gives each replica a deterministic, unique system name without manual configuration.

## Deployment mode overlay

Use vars to select a configuration overlay directory at sync time:

```yaml
spec:
  sync:
    profiles:
      frontend:
        vars:
          deploymentMode: "frontend"
        mappings:
          - source: "config/overlays/{{.Vars.deploymentMode}}"
            destination: "config/resources/{{.Vars.deploymentMode}}"
            type: dir
```

The `{{.Vars.deploymentMode}}` in the **source path** selects `config/overlays/frontend/` from Git, a directory that exists only for this profile. The destination places the overlay in its own resource collection.

Since the release after v0.8.4, if `config/overlays/<mode>/` does not exist at the synced commit, the agent skips this mapping and leaves its destination untouched. Set `required: true` to make a missing overlay fail the sync instead. In v0.8.4 and earlier, a missing optional source fails the sync.

## Alternative: JSON patches for targeted field updates

To change only a few JSON fields when you do not want to add `{{...}}` placeholders to the source files, use [JSON Patches](./json-patches.md) instead. Specify an sjson dot-notation path and value; the agent applies the change after staging without touching the rest of the file.

| Approach | When to use |
|----------|-------------|
| `template: true` | Source files are authored with `{{...}}` syntax; works on any text format |
| `patches` | You want to override specific JSON field values without modifying source files |

Both can be used on the same mapping: `template: true` runs first, then patches are applied.

## Binary file protection

When `template: true` is set, a file that contains a null byte (`\x00`) fails the whole sync. The agent stops before it writes anything to `/ignition-data/`, and the gateway reports `Error`. This prevents corruption of images, modules and other binary files.

If a mapping includes both text and binary files, either:
1. Use separate mappings: one with `template: true` for text, one without for binary files.
2. Exclude the binary files with `excludePatterns`. Patterns match the destination path. Excluded files are not synced at all, and they are not deleted from the gateway.

## Error messages

| Error | Cause | Fix |
|-------|-------|-----|
| `template=true on binary file is not supported: <path>` | File contains null bytes | Use a separate mapping for binary files |
| `templating <dest>: resolving template in <path>: ... map has no entry for key "<key>"` | `{{.Vars.key}}` references a key not in `vars`, or `{{.Labels.key}}` references a label the pod does not have | Add the missing key to `vars` in the profile or defaults, add the label, or use `{{index .Labels "key"}}` |
| `parsing template "<tmpl>": ...` | Invalid Go template syntax in file | Fix the `{{...}}` syntax in the source file |

## Full example

```yaml
apiVersion: stoker.io/v1alpha1
kind: GatewaySync
metadata:
  name: multi-site-sync
  namespace: production
spec:
  git:
    repo: "https://github.com/org/ignition-config.git"
    ref: "main"
    auth:
      githubApp:
        appId: 123456
        installationId: 789012
        privateKeySecretRef:
          name: github-app-key
          key: privateKey
  gateway:
    port: 8088
    api:
      secretName: gw-api-key
  sync:
    defaults:
      vars:
        environment: "production"
        historyProvider: "db-historian"
    profiles:
      site:
        vars:
          deploymentMode: "standard"
        mappings:
          - source: "config/system-properties/config.json"
            destination: "config/resources/core/ignition/system-properties/config.json"
            type: file
            template: true   # resolves {{.GatewayName}} in the system name
          - source: "projects"
            destination: "projects"
            type: dir
            required: true   # projects not in Git are deleted from the gateway
```
