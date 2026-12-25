---
sidebar_position: 1
slug: /reference/gatewaysync-cr
title: GatewaySync CR
description: Full reference for the GatewaySync custom resource.
---

# GatewaySync CR Reference

Use the `GatewaySync` custom resource to define the Git repository to sync from, authentication, polling behavior, gateway connection settings, sync profiles, and agent configuration.

```yaml
apiVersion: stoker.io/v1alpha1
kind: GatewaySync
metadata:
  name: my-gatewaysync
  namespace: my-namespace
spec:
  git:
    repo: "https://github.com/org/repo.git"
    ref: "main"
    auth:
      token:
        secretRef:
          name: git-token
          key: token
  polling:
    enabled: true
    interval: "60s"
  gateway:
    port: 8088
    tls: false
    api:
      secretName: gw-api-key
  sync:
    defaults:
      excludePatterns:
        - "**/.gitkeep"
        - "**/.resources/**"
      syncPeriod: 30
      designerSessionPolicy: proceed
    profiles:
      standard:
        mappings:
          - source: "services/{{.GatewayName}}/projects"
            destination: "projects"
            type: dir
            required: true
          - source: "shared/system-properties/config.json"
            destination: "config/resources/core/ignition/system-properties/config.json"
            type: file
        syncPeriod: 60
        designerSessionPolicy: wait
  # agent: {}  # optional: sidecar image defaults come from the Helm chart's agentImage values
  paused: false
```

`spec.git`, `spec.gateway` and `spec.sync` are required.

## `spec.git`

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `repo` | string | Yes | None | Git repository URL (SSH or HTTPS) |
| `ref` | string | Yes | None | Git reference to sync: branch, tag, or commit SHA |
| `auth` | object | No | None | Git authentication configuration |

### `spec.git.auth`

Specify exactly one authentication method. The API server does not enforce this, and if you set more than one, the controller and the agent can use different methods. Omit `auth` for public repositories.

#### Token authentication

```yaml
auth:
  token:
    secretRef:
      name: git-token
      key: token
```

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `token.secretRef.name` | string | Yes | None | Name of the Secret |
| `token.secretRef.key` | string | Yes | None | Key within the Secret |

#### SSH key authentication

```yaml
auth:
  sshKey:
    secretRef:
      name: ssh-key
      key: id_ed25519
    knownHosts:                # optional: enables host key verification
      secretRef:
        name: ssh-known-hosts
        key: known_hosts
```

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `sshKey.secretRef.name` | string | Yes | None | Name of the Secret containing the SSH private key |
| `sshKey.secretRef.key` | string | Yes | None | Key within the Secret |
| `sshKey.knownHosts.secretRef.name` | string | No | None | Name of a Secret containing SSH `known_hosts` data |
| `sshKey.knownHosts.secretRef.key` | string | No | None | Key within the known_hosts Secret |

When `knownHosts` is omitted, SSH connections use `InsecureIgnoreHostKey` (no MITM protection). The controller sets a `SSHHostKeyVerification=False` warning condition to flag this. See the [Git Authentication guide](../guides/git-authentication.md#verify-the-ssh-host-key-recommended) for setup instructions.

#### GitHub App authentication

```yaml
auth:
  githubApp:
    appId: 12345
    installationId: 67890
    privateKeySecretRef:
      name: github-app-key
      key: private-key.pem
    apiBaseURL: "https://github.example.com/api/v3"  # optional, for GitHub Enterprise
```

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `githubApp.appId` | integer | Yes | None | GitHub App ID |
| `githubApp.installationId` | integer | Yes | None | GitHub App installation ID |
| `githubApp.privateKeySecretRef.name` | string | Yes | None | Name of the Secret containing the PEM key |
| `githubApp.privateKeySecretRef.key` | string | Yes | None | Key within the Secret |
| `githubApp.apiBaseURL` | string | No | None | GitHub API base URL (runtime default: `https://api.github.com`). Set this for GitHub Enterprise Server. |

The controller exchanges the PEM private key for a short-lived installation access token (1-hour expiry), caches it with a 5-minute pre-expiry refresh, and writes it to a controller-managed Secret (`stoker-github-token-{crName}`). The agent mounts this Secret at `/etc/stoker/git-token/token`. The PEM key never leaves the controller namespace; agent pods do not mount the PEM secret.

## `spec.polling`

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `enabled` | bool | No | `true` | Whether periodic polling for Git changes is active |
| `interval` | string | No | `"60s"` | Polling period as a Go duration (for example `"60s"` or `"5m"`). The value is not validated; an unparseable value falls back to `60s`. |

:::tip
If you configure a [webhook receiver](/reference/helm-values#push-receiver-webhook) for push-event-driven sync, you can set `polling.enabled: false` or increase the interval to reduce API calls.
:::

## `spec.gateway`

`spec.gateway` is required, because `api.secretName` is required.

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `port` | int32 | No | `8088` | Ignition gateway API port |
| `tls` | bool | No | `false` | Enable TLS for gateway API connections |
| `api.secretName` | string | Yes | None | Name of the Secret containing the Ignition API key |
| `api.secretKey` | string | No | `"apiKey"` | Key within the Secret |

## `spec.sync`

The `sync` section contains baseline defaults and named profiles.

### `spec.sync.defaults`

Baseline settings inherited by all profiles. Individual profiles can override these values.

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `excludePatterns` | []string | No | `["**/.git/", "**/.gitkeep", "**/.resources/**"]` | Glob patterns for paths to exclude from sync and from orphan cleanup. See the note below. |
| `vars` | map[string]string | No | None | Default template variables inherited by all profiles. Profile `vars` override these per key. Keys must be valid identifiers (letters, digits, underscores; no dashes). |
| `syncPeriod` | int32 | No | `30` | Interval, in seconds, of the agent's fallback check (min 5, max 3600). The agent also checks the metadata ConfigMap every 3 seconds, so new commits apply within seconds. A check syncs only when the commit or the resolved profile changed; it does not re-apply files to undo local edits on the gateway, but it does [report them](../guides/drift-detection.md). |
| `designerSessionPolicy` | string | No | `"proceed"` | Behavior when Designer sessions are active: `proceed`, `wait`, or `fail` |
| `dryRun` | bool | No | `false` | Build staging and compare it with `/ignition-data/` without changing it. The agent writes the number of files it would add, modify and delete (`dryRunDiffAdded`, `dryRunDiffModified`, `dryRunDiffDeleted`) to the `stoker-status-{crName}` ConfigMap, skips the scan API, and reports the gateway `Synced`. |
| `paused` | bool | No | `false` | Stop writing files for every profile that does not override it. The agent still picks up new commits and reports the gateway `Synced` at that commit, even though no files changed. Unpausing re-syncs the current commit. |
| `driftIgnorePatterns` | []string | No | None | Glob patterns for destination paths that [drift detection](../guides/drift-detection.md) skips. Matching files are still synced. `"**"` turns drift detection off. |

:::note
The agent always excludes `**/.git`, `**/.git/**`, `**/.gitkeep`, `**/.resources` and `**/.resources/**`, even if you omit them. Setting `excludePatterns` replaces the default list shown above; it does not add to it.

Patterns are [doublestar](https://github.com/bmatcuk/doublestar) globs matched against the path relative to `/ignition-data/` (the destination side, not the repository path). A path that matches an exclude pattern is neither synced from Git nor deleted by orphan cleanup.
:::

### `spec.sync.profiles`

A map of named sync profiles. Each key is the profile name, referenced by the `stoker.io/profile` pod annotation. Gateways without a `stoker.io/profile` annotation use the profile named `default`. If no `default` profile exists, those gateways report `Error`. At least one profile must be defined; the API server rejects an empty map.

```yaml
sync:
  profiles:
    standard:
      mappings:
        - source: "services/{{.GatewayName}}/projects"
          destination: "projects"
          type: dir
          required: true
      syncPeriod: 60
    minimal:
      mappings:
        - source: "shared/system-properties/config.json"
          destination: "config/resources/core/ignition/system-properties/config.json"
          type: file
```

Each profile supports the following fields:

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `mappings` | []object | Yes | None | Ordered list of source-to-destination file mappings (at least one) |
| `excludePatterns` | []string | No | None | Additional glob patterns, added to `spec.sync.defaults.excludePatterns` |
| `vars` | map[string]string | No | None | Custom template variables available as `{{.Vars.key}}`. Keys must be valid identifiers (letters, digits, underscores; no dashes). |
| `syncPeriod` | int32 | No | inherited | Overrides `spec.sync.defaults.syncPeriod` (min 5, max 3600) |
| `dryRun` | bool | No | inherited | Overrides `spec.sync.defaults.dryRun` |
| `designerSessionPolicy` | string | No | inherited | Overrides `spec.sync.defaults.designerSessionPolicy` (`proceed`, `wait`, or `fail`) |
| `paused` | bool | No | inherited | Overrides `spec.sync.defaults.paused` |
| `driftIgnorePatterns` | []string | No | None | Additional glob patterns, added to `spec.sync.defaults.driftIgnorePatterns` |

#### Mappings

An ordered list of source-to-destination file mappings. The agent stages mappings top to bottom, so a file from a later mapping replaces the same file from an earlier one.

:::info Orphan cleanup
After every sync, the agent deletes files under a mapping's `destination` that an earlier sync wrote and that are no longer in Git. The agent keeps the list of synced files in `.stoker-sync-manifest.json` in the gateway data directory. Files that Ignition writes itself, such as `config/local/`, `config/resources/local/` and `config/ignition/tags/valueStore.idb`, are never on that list, so cleanup never deletes them.

Synced files are still overwritten on every sync, so edits made on the gateway to a file that comes from Git are lost. Paths that match `excludePatterns` and `**/.resources/**` are neither synced nor deleted.

The first sync after upgrading to a version with this behavior records the list and deletes nothing. Delete files that were removed from Git before the upgrade by hand once. To preview deletions, set `dryRun: true` and check the deleted-file count.
:::

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `source` | string | Yes | None | Repo-relative path to copy from. Absolute paths and `..` are rejected. |
| `destination` | string | Yes | None | Path relative to the Ignition data directory (`/ignition-data/`). Absolute paths and `..` are rejected. |
| `type` | string | No | inferred | Entry type: `"dir"` or `"file"`. When omitted, the agent infers the type from the repository at sync time. |
| `required` | bool | No | `false` | Fail the sync if the source path does not exist at the resolved commit. When `false`, a missing source is skipped. |
| `template` | bool | No | `false` | Resolve Go template variables inside file **contents** at sync time. A file containing a null byte fails the sync. See [Content Templating](../guides/content-templating.md). |
| `patches` | []object | No | None | Targeted JSON field updates applied at sync time. See [JSON Patches](../guides/json-patches.md). |

:::note
`type` is inferred from the source path at sync time, so you do not have to set it. If you set it, the agent checks it and fails the sync when the source is the other type.

Since v0.9.1, if the source does not exist and `required` is `false`, the agent leaves the mapping out of that sync: nothing is copied, and nothing under its destination is deleted. If `required` is `true`, the sync fails. In v0.8.4 and earlier, a missing optional source fails the sync.
:::

#### `patches`

Each entry in `patches` applies one set of JSON field updates to files matched by the `file` glob:

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `file` | string | No | the mapped file (file mappings) | Path relative to the mapping's destination. Supports doublestar globs (`**/*.json`). For **file mappings** (`type: file`), omit it to target the mapped file itself. A pattern that matches no file does nothing and reports no error. |
| `set` | map[string]string | Yes | None | sjson dot-notation paths to values (at least one). Values support Go template syntax (same variables as `template: true`). |

```yaml
mappings:
  - source: "config/resources/core/ignition/system-properties/config.json"
    destination: "config/resources/core/ignition/system-properties/config.json"
    type: file
    patches:
      - set:
          systemName: "{{ .GatewayName }}"
  # Illustrative directory: replace with the resource directory on your gateway.
  - source: "shared/db-connections"
    destination: "config/resources/core/example-module/db-connections"
    type: dir
    patches:
      - file: "*/config.json"
        set:
          connection.host: "{{ .Vars.dbHost }}"
```

See the [JSON Patches guide](../guides/json-patches.md) for full examples, type inference rules, and path syntax.

#### Template variables

Both `source` and `destination` support Go template variables:

| Variable | Description | Example |
|----------|-------------|---------|
| `{{.GatewayName}}` | Value of the `stoker.io/gateway-name` pod annotation. If the annotation is not set, this is the pod name. Set the annotation on every gateway whose paths use this variable. | `sites/{{.GatewayName}}/projects` |
| `{{.PodName}}` | Kubernetes pod name | `system-{{.PodName}}` |
| `{{.PodOrdinal}}` | StatefulSet replica index (`0`, `1`, `2`, ...). Sourced from the `apps.kubernetes.io/pod-index` label (K8s 1.27+), with a fallback to a numeric suffix of the pod name. Usually `0` for non-StatefulSet pods. | `"{{.Vars.projectName}}-{{.PodOrdinal}}"` |
| `{{.CRName}}` | Name of the GatewaySync CR that owns this sync | `config/{{.CRName}}/resources` |
| `{{.Labels.key}}` | Any label on the gateway pod. `key` must be a simple identifier (letters, digits, underscores). See note below. | `sites/{{.Labels.site}}/projects` |
| `{{.Vars.key}}` | Custom variable from profile or defaults `vars` (profile overrides default per key) | `site{{.Vars.siteNumber}}/scripts` |
| `{{.Namespace}}` | Pod namespace | `config/{{.Namespace}}/overlay` |
| `{{.Ref}}` | The ref as written in `spec.git.ref`, or the webhook-requested ref, for example `main` or `v1.2.0` | None |
| `{{.Commit}}` | Full 40-character commit SHA | None |

Using `{{.GatewayName}}` or `{{.Labels.key}}` in source paths lets a single profile serve multiple gateways, each syncing from its own directory in the repo.

##### Example: StatefulSet replica systemName with `{{.PodOrdinal}}`

For StatefulSets with multiple replicas, use `{{.PodOrdinal}}` to produce a unique, stable name per replica:

```yaml
sync:
  defaults:
    vars:
      projectName: "my-gateway"   # key must be a valid identifier
  profiles:
    frontend:
      mappings:
        - source: "config/system-properties/config.json"
          destination: "config/resources/core/ignition/system-properties/config.json"
          type: file
          patches:
            - set:
                systemName: "{{.Vars.projectName}}-{{.PodOrdinal}}"
                # → my-gateway-0, my-gateway-1, my-gateway-2, ...
```

The `-` between `}}` and `{{` is literal text outside the template delimiters; this is valid syntax even though dashes cannot appear *inside* `{{ }}`.

##### Example: label-based routing

Add a `site` label to each gateway pod and use it in the profile:

```yaml
sync:
  profiles:
    standard:
      mappings:
        - source: "services/{{.Labels.site}}/projects"
          destination: "projects"
          type: dir
          required: true
```

A pod with label `site: ignition-blue` syncs from `services/ignition-blue/`, while `site: ignition-red` syncs from `services/ignition-red/`: same profile, different files.

:::note
**Label and var key naming constraint:** Go's template engine requires map keys to be valid identifiers when accessed with dot notation. Keys must use only letters, digits, and underscores (dashes, dots, and slashes are not supported).

- `{{.Labels.site}}` ✅ (simple identifier)
- `{{.Labels.my-label}}` ❌ (parse error: `bad character '-'`)
- `{{.Labels.app.kubernetes.io}}` ❌ (fails at sync time: `map has no entry for key "app"`)

For labels whose keys contain dots, dashes or slashes, use the `index` function: `{{index .Labels "app.kubernetes.io/instance"}}`. `index` returns an empty string for a missing label instead of failing. For the replica index, use `{{.PodOrdinal}}`.

A reference to a missing key with dot notation, such as `{{.Vars.missing}}` or `{{.Labels.missing}}`, fails the sync.

The same identifier rule applies to `vars` keys: `{{.Vars.myVar}}` ✅, `{{.Vars.my-var}}` ❌. The API server accepts a CR with an invalid var key, but the controller sets `ProfilesValid=False` and `Ready=False` and names the key in the condition message.

`{{.Labels.key}}` reads from the pod's Kubernetes labels at sync time. The agent needs `get` permission on pods (included in the agent ClusterRole).
:::

#### Designer session policy

Controls sync behavior when Ignition Designer sessions are active on the gateway. You can set it at the defaults level or override it per profile.

| Value | Behavior |
|-------|----------|
| `proceed` (default) | Logs a warning and continues the sync |
| `wait` | Retries every 10 seconds until sessions close, for up to 5 minutes, then skips the sync and reports `Error` |
| `fail` | Aborts the sync and reports `Error` |

## `spec.agent`

Omitting `spec.agent` entirely is the normal case. When `spec.agent.image.repository` is not set, the webhook resolves the sidecar image from the `DEFAULT_AGENT_IMAGE` environment variable, which the Helm chart sets through its `agentImage` values. Specify `spec.agent.image.*` only when overriding the chart default.

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `image.repository` | string | No | `DEFAULT_AGENT_IMAGE` from the Helm chart | Agent image repository. `tag` takes effect only with `repository` set; a `tag` without `repository` is ignored. |
| `image.tag` | string | No | `latest` (when `repository` is set) | Agent image tag |
| `image.pullPolicy` | string | No | `IfNotPresent` | Image pull policy |
| `resources` | object | No | requests `50m`/`64Mi`, limits `200m`/`256Mi` | Agent container resource requirements |

The webhook applies these settings when a pod is created. Running pods keep their agent until you recreate them.

## `spec.paused`

When set to `true`, the controller stops reconciling the CR. It does not resolve the Git ref, update the metadata ConfigMap, or refresh gateway status. It sets `Ready=False` with reason `Paused`. Agents get no new commits or profile changes, but they keep the files they already synced.

While the CR is paused, the webhook rejects new pods that request injection for it, so a recreated gateway pod cannot start. To stop file changes for some gateways but not others, use `paused` on a profile instead.

## Pod Annotations

Gateways are discovered by pod annotations. These are typically set through `podAnnotations` in the Ignition Helm chart values:

| Annotation | Required | Description |
|---|---|---|
| `stoker.io/inject` | Yes | Set to `"true"` to trigger sidecar injection |
| `stoker.io/cr-name` | No | Name of the GatewaySync CR to sync from. If omitted and the namespace has exactly one GatewaySync, the webhook fills it in. With zero or several CRs, the webhook rejects the pod. |
| `stoker.io/profile` | No | Name of the sync profile in `spec.sync.profiles`. The webhook rejects the pod if the profile does not exist. If unset, the agent uses the profile named `default`. If there is no `default` profile, the gateway reports `Error`. |
| `stoker.io/gateway-name` | No | Gateway identity used for `{{.GatewayName}}` and the status ConfigMap key. If unset, the agent uses the pod name. In `status.discoveredGateways[].name`, the controller falls back to the `app.kubernetes.io/name` label, then the pod name. |

## Status

The controller manages the GatewaySync CR status, which reports:

| Field | Type | Description |
|-------|------|-------------|
| `observedGeneration` | int64 | Most recent spec generation observed by the controller |
| `lastSyncRef` | string | Git ref that resolved to `lastSyncCommit` (updated together with the commit) |
| `lastSyncCommit` | string | Full 40-character Git commit SHA |
| `lastSyncCommitShort` | string | Abbreviated 7-character commit SHA (used in printer columns) |
| `lastSyncTime` | timestamp | Time of the last commit change (only updates when the resolved commit changes) |
| `refResolutionStatus` | string | `Resolved` or `Error`. Empty before the first resolution. The enum also allows `NotResolved` and `Resolving`, but the controller does not set them. |
| `profileCount` | int32 | Number of profiles defined in `spec.sync.profiles` |
| `discoveredGateways` | []object | Gateway pods discovered by the controller. See [sub-table below](#discoveredgateways-fields). |
| `conditions` | []Condition | Standard Kubernetes conditions. See [Conditions](#conditions). |

### `discoveredGateways` fields

Each entry in `status.discoveredGateways` represents a single discovered gateway pod:

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Gateway identity: the `stoker.io/gateway-name` annotation, else the `app.kubernetes.io/name` label, else the pod name |
| `namespace` | string | Namespace of the gateway pod |
| `podName` | string | Name of the gateway pod |
| `serviceAccountName` | string | ServiceAccount used by the gateway pod |
| `profile` | string | Value of the pod's `stoker.io/profile` annotation (empty when the pod uses `default`) |
| `syncStatus` | string | Current sync state: `Pending`, `Synced`, `Error`, or `MissingSidecar` |
| `lastSyncTime` | timestamp | When this gateway was last synced |
| `lastSyncDuration` | string | How long the last sync took (for example `"1.23s"`) |
| `syncedCommit` | string | Full Git commit SHA currently synced to this gateway |
| `syncedRef` | string | Git ref currently synced to this gateway |
| `agentVersion` | string | Version of the sync agent sidecar on this gateway |
| `lastScanResult` | string | Summary of the last Ignition scan API response |
| `filesChanged` | int32 | Files added, modified and deleted in the last sync (in a dry run, the files that would change) |
| `projectsSynced` | []string | Ignition project names synced to this gateway |
| `drift` | object | Files changed on the gateway since the last sync: the counts `modified`, `missing` and `added`, up to 10 paths in `files`, and `detectedAt`. Unset until the agent has checked. See [Drift Detection](../guides/drift-detection.md). |

### Printer columns

`kubectl get gs` shows these columns by default:

```text
NAME         REF    GATEWAYS     READY   STATUS              AGE
my-gateway   main   1/1 synced   True    All gateways synced 5m
```

`kubectl get gs -o wide` adds `COMMIT`, `PROFILES`, and `LAST SYNC`.

### Sync status lifecycle

Gateways progress through these sync states:

1. **Pending:** the initial sync completed (files written) but the gateway has not been validated yet
2. **Synced:** the Ignition scan API confirmed both `/scan/projects` and `/scan/config` returned HTTP 200 (in a dry run, staging succeeded)
3. **Error:** the sync failed. Causes include a Git fetch error, a missing profile, a missing `required` source, a template or patch error, the designer session policy blocking the sync, or a scan API call that returned non-200 or could not be reached. The agent retries with backoff.

A gateway enters **MissingSidecar** when the pod has `stoker.io/inject: "true"` but no `stoker-agent` sidecar. This is not a step in the sequence above. It usually means the webhook was unavailable when the pod was created, or the namespace lacks the `stoker.io/injection=enabled` label. Delete the pod so it is recreated with the sidecar.

Gateways are discovered only while their pod is in the `Running` phase. With no gateways, `AllGatewaysSynced` is `False` (`0/0 synced`) and `Ready` is `False`.

The `AllGatewaysSynced` condition is `True` only when all discovered gateways report `Synced` **at the commit the CR currently wants** (`status.lastSyncCommit`). A gateway whose agent reports `Synced` at an older commit is counted separately, and the condition message says so, for example `0/2 synced (2 on an older commit)` for the few seconds after a new commit while agents catch up.

The controller also ignores a status entry that cannot belong to the current pod: one whose `lastSyncTime` is earlier than the pod's `creationTimestamp` (left by a previous pod with the same name), or any entry for a pod without the `stoker-agent` sidecar. Such a gateway shows `Pending` or `MissingSidecar` until its own agent reports.

### Conditions

| Type | Description |
|------|-------------|
| `RefResolved` | The controller successfully resolved the Git ref to a commit SHA |
| `ProfilesValid` | All profiles pass validation: no absolute paths or `..` in `source` or `destination`, and every `vars` key is a valid identifier |
| `AllGatewaysSynced` | All discovered gateway pods report `Synced` status at the desired commit (`status.lastSyncCommit`) |
| `DriftDetected` | `True` when files on any gateway changed since its last sync, `False` when none did, `Unknown` before the first check. Informational: it does not affect `Ready`. |
| `SidecarInjected` | All discovered gateway pods have the stoker-agent sidecar container |
| `SSHHostKeyVerification` | SSH host key verification status: `True` when `knownHosts` is configured, `False` (warning) when SSH auth is used without it. Only present on CRs using SSH key authentication. |
| `Ready` | `True` when `RefResolved`, `ProfilesValid`, and `AllGatewaysSynced` are all `True`. `False` with reason `Paused` when `spec.paused` is `true`. |
