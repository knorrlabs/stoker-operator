---
sidebar_position: 4
title: JSON Patches
description: Apply targeted JSON field updates at sync time without modifying source files.
---

# JSON Patches

Use patches to change a few JSON fields per gateway without adding placeholders to the source file. The agent updates the fields in the staged copy at sync time, for example database hosts, system names or port numbers, and never modifies the source files in Git.

## Before you begin

- A `GatewaySync` CR with a working profile, and at least one gateway pod with the `stoker-agent` sidecar.
- The JSON files you want to patch committed to Git as valid JSON.
- The `stoker.io/gateway-name` annotation set on each gateway pod if you use `{{.GatewayName}}`. Without it, `{{.GatewayName}}` is the pod name.

## How it works

Add a `patches` block to any mapping. Each patch specifies:
- **`file`:** which file or files to patch, as a path relative to the mapping's destination (supports doublestar globs). For file mappings, you can omit `file`; the patch then targets the mapped file itself. If the pattern matches no staged file, the patch does nothing and no error is reported, so check the spelling. `*` does not cross directories (`*.json` matches only top-level files); use `**/*.json` for nested files.
- **`set`:** a map of [sjson-style dot-notation paths](https://github.com/tidwall/sjson#path-syntax) to values. Values can contain Go template syntax (the same variables available in `template: true`).

The agent copies files from Git into staging, then applies patches in place before writing to `/ignition-data/`.

:::warning
Patches change only the staged copy, but the mapping still manages its whole destination. After every sync, the agent deletes files under the destination that are not in Git, including resources the gateway or the Designer created. Prefer `type: file` mappings for single files such as `system-properties/config.json`. See [Mappings](../reference/gatewaysync-cr.md#mappings) for the deletion scope and how to protect paths with `excludePatterns`.
:::

## When to use patches vs `template: true`

| Use case | Use |
|----------|-----|
| Override a few specific JSON field values per gateway | **`patches`** |
| Files authored with `{{...}}` syntax intentionally | **`template: true`** |
| Non-JSON text files with variable placeholders | **`template: true`** |
| Updating database hosts, system names, ports in JSON | **`patches`** |
| Directory contains binary files and JSON files to change | **`patches`** on the JSON files only |

`patches` works only on valid JSON. If a matched file is not valid JSON, the whole sync fails before anything is written to the gateway. `template: true` works on any text file but needs `{{...}}` syntax in the source.

## Patch value type inference

Patch values are resolved as Go templates first, then type-inferred before being set:

| Value string | Inferred type | Result in JSON |
|---|---|---|
| `"true"` / `"false"` | bool | `true` / `false` |
| `"9090"`, `"3.14"` | number | `9090`, `3.14` |
| `"\"quoted string\""` | string | `"quoted string"` |
| `"my-gateway"` | string (fallback) | `"my-gateway"` |
| `"null"` | null | `null` |
| `"{\"a\":1}"`, `"[1,2]"` | object / array | `{"a":1}`, `[1,2]` |

You can set boolean flags, numeric ports and string values without extra quoting: write the value you want. To store a value that looks like a number or boolean as a string, quote it: `port: "\"5432\""` gives `"5432"`. Integers larger than 2^53 lose precision; quote them.

## Examples

### File mapping: patch the mapped file itself

When the mapping targets a single file, omit `file` and the patch applies to that file. This is the recommended way to set the system name:

```yaml
spec:
  sync:
    profiles:
      default:
        mappings:
          - source: "config/system-properties/config.json"
            destination: "config/resources/core/ignition/system-properties/config.json"
            type: file
            patches:
              - set:
                  systemName: "{{ .GatewayName }}"
```

The agent copies `config/system-properties/config.json` from Git, sets `systemName` to the gateway's `stoker.io/gateway-name` annotation (or the pod name if the annotation is not set), and writes the result to `config/resources/core/ignition/system-properties/config.json`. Because this is a file mapping, the agent manages only that one file.

:::note
For file mappings, `file` defaults to the base name of the mapped file when omitted. If you specify `file`, it is matched against the mapped file's base name (globs are supported).
:::

### Directory mapping: patch a specific file

In a directory mapping, `file` selects files relative to the destination:

```yaml
mappings:
  # Illustrative directory: replace with the resource directory on your gateway.
  - source: "shared/connections"
    destination: "config/resources/core/example-module/connections"
    type: dir
    patches:
      - file: "plant-db/config.json"
        set:
          connection.host: "{{ .Vars.dbHost }}"
```

All other files in the directory are copied unchanged.

### Glob: patch multiple files in a directory

Use a doublestar glob to patch all matching files in a directory mapping:

```yaml
mappings:
  - source: "shared/connections"
    destination: "config/resources/core/example-module/connections"
    type: dir
    patches:
      - file: "*/config.json"
        set:
          host: "{{ .Vars.dbHost }}"
          port: "{{ .Vars.dbPort }}"
```

Every `config.json` one level below the destination gets its `host` and `port` fields updated. Files the glob does not match are untouched.

### Multiple patches on one mapping

A single mapping can carry multiple patch blocks, each targeting different files or setting different fields:

```yaml
mappings:
  - source: "shared/connections"
    destination: "config/resources/core/example-module/connections"
    type: dir
    patches:
      - file: "plant-db/config.json"
        set:
          connection.host: "{{ .Vars.plantDbHost }}"
      - file: "history-db/config.json"
        set:
          connection.host: "{{ .Vars.historyDbHost }}"
```

The agent applies the entries in one `set` in no fixed order, so do not set a parent path and its child path in the same patch. If a later mapping writes the same destination file, it replaces the earlier mapping's patched copy, because patches run per mapping during staging.

### Patches with `vars`

Combine patches with `spec.sync.defaults.vars` for environment-wide values:

```yaml
spec:
  sync:
    defaults:
      vars:
        dbHost: "postgres.prod.svc.cluster.local"
        dbPort: "5432"
    profiles:
      default:
        mappings:
          - source: "shared/connections"
            destination: "config/resources/core/example-module/connections"
            type: dir
            patches:
              - file: "*/config.json"
                set:
                  host: "{{ .Vars.dbHost }}"
                  port: "{{ .Vars.dbPort }}"
```

Profile-level `vars` override default `vars` per key, so a development profile can use different database hosts while sharing the same mapping structure.

## Mapping `type`

:::note
The `type` field in a mapping is optional. When omitted, the agent checks the source path at sync time to determine whether it is a file or directory. If you specify `type`, the agent validates it against the repository; a mismatch fails the sync.

Since the release after v0.8.4, if the source does not exist and `required` is `false`, the agent leaves the mapping out of that sync and does not apply its patches. With `required: true`, the sync fails. In v0.8.4 and earlier, a missing optional source fails the sync.
:::

## sjson path syntax

Paths follow [tidwall/sjson](https://github.com/tidwall/sjson#path-syntax) dot-notation:

| Path | Effect |
|------|--------|
| `systemName` | Top-level key |
| `connection.host` | Nested key |
| `networkInterfaces.0.address` | Array element by index |
| `tags.-1` | Append to array |

Paths are case-sensitive. Escape a `.` that is part of a key with a backslash: `connection\.name` unquoted in YAML, or `"connection\\.name"` in YAML double quotes. See the sjson docs for other special characters.

## Patches and `template: true` together

You can set `patches` and `template: true` on the same mapping. When both are enabled, `template: true` rendering runs first (resolving `{{...}}` in file contents), then patches are applied. This lets you combine authored template syntax with targeted field overrides on the same files.

```yaml
mappings:
  - source: "config/system-properties/config.json"
    destination: "config/resources/core/ignition/system-properties/config.json"
    type: file
    template: true      # resolves {{.GatewayName}} etc. in the file
    patches:
      - set:
          httpPort: "{{ .Vars.gatewayPort }}"   # also override the port
```

## Verify the result

After you apply the CR, check that the gateway synced and that the field has the expected value:

```bash
kubectl get gs <name>
kubectl exec <pod> -c stoker-agent -- \
  cat /ignition-data/config/resources/core/ignition/system-properties/config.json
```

The `READY` column shows `True`, and the patched fields hold the resolved values. If the gateway shows `Error`, check the agent logs for the messages below.

## Error messages

| Error | Cause | Fix |
|-------|-------|-----|
| `file is not valid JSON` | A matched file isn't valid JSON | Patches only work on JSON files; check the glob or `file` field |
| `invalid patch file pattern "<pattern>"` | Malformed doublestar glob | Fix the glob syntax in the `file` field |
| `sjson.Set "<path>": ...` | sjson path error | Check path syntax against the sjson docs |
| `resolving patch value for path "<path>"` | Template error in a `set` value | Check `{{...}}` syntax and that referenced vars exist |
| `type mismatch: spec says "dir" but <path> is a file` | Explicit `type` field doesn't match the repository | Remove `type` to let it be inferred, or fix the value |

## Full example

```yaml
apiVersion: stoker.io/v1alpha1
kind: GatewaySync
metadata:
  name: site-sync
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
        dbHost: "postgres.prod.svc.cluster.local"
        dbPort: "5432"
        gatewayPort: "8088"
    profiles:
      site:
        mappings:
          # System name: single file, so only this file is managed
          - source: "config/system-properties/config.json"
            destination: "config/resources/core/ignition/system-properties/config.json"
            type: file
            patches:
              - set:
                  systemName: "{{ .GatewayName }}"
                  httpPort: "{{ .Vars.gatewayPort }}"

          # Connections: illustrative path, replace with your gateway's resource directory
          - source: "shared/connections"
            destination: "config/resources/core/example-module/connections"
            type: dir
            patches:
              - file: "*/config.json"
                set:
                  connection.host: "{{ .Vars.dbHost }}"
                  connection.port: "{{ .Vars.dbPort }}"

          # Projects: synced as-is; projects not in Git are deleted from the gateway
          - source: "projects"
            destination: "projects"
            required: true
```
