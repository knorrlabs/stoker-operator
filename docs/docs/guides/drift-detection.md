---
sidebar_position: 7
title: Drift Detection
description: See when files on a gateway no longer match the last sync from Git.
---

# Drift Detection

A gateway drifts when someone changes a synced file on the gateway itself, for example by saving a view in the Designer or a tag provider in the gateway web interface. The agent checks for this every `syncPeriod` seconds (30 by default) and reports what changed. It is always on and needs no configuration.

Drift is **reported, never reverted**. It does not change `Ready`, `AllGatewaysSynced` or a gateway's `syncStatus`, so a hand edit never fails a rollout.

:::warning
The next sync overwrites hand edits to synced files. A new commit, a change to the profile, or a restart of the gateway pod all start a sync. To keep an edit, commit it to Git first.
:::

## See drift

`kubectl get gs` shows how many gateways have drifted:

```text
NAME         REF    GATEWAYS                 READY   STATUS                AGE
my-gateway   main   3/3 synced (1 drifted)   True    All gateways synced   5d
```

The `DriftDetected` condition names the gateways, and each gateway's status lists the files:

```bash
kubectl get gs my-gateway -o json | jq '.status.discoveredGateways[] | {name, drift}'
```

```json
{
  "name": "ignition-blue",
  "drift": {
    "modified": 1,
    "missing": 0,
    "added": 1,
    "files": [
      "projects/demo/project.json",
      "projects/demo/com.inductiveautomation.perspective/views/new/view.json"
    ],
    "detectedAt": "2026-12-23T07:01:25Z"
  }
}
```

`files` holds at most 10 paths. The agent log lists all of them. The agent also records a `DriftDetected` event when the drifted files change, and `DriftResolved` when they match again. To get an alert, see [Monitoring](./monitoring.md#alerting-rules).

## What counts as drift

| Change | Where it is detected |
|--------|----------------------|
| `modified`: a synced file has different content | Every synced file |
| `missing`: a synced file was deleted | Every synced file |
| `added`: a file that is not in Git | Only under a mapping's destination, in projects that have at least one synced file |

New files under `config/` are not reported, because Ignition creates resources there on its own. A new project that Git knows nothing about is not reported either.

Saving a resource without changing it does not count. Ignition rewrites the files on every save, so the agent ignores JSON formatting and key order, the timestamp, user and signature in `resource.json`, unset (`null`) settings in `config.json`, and the order of security levels.

Checks start after the [post-commission re-sync](../overview/architecture.md#post-commission-re-sync), so files that commissioning overwrites are not reported. A profile that is paused or in dry-run mode is not checked, and neither is a CR with `spec.paused`.

## Changes you did not make

Some cases can report drift although nobody meant to change anything:

- **The gateway name differs from Git.** When the gateway container starts with a name (the `-n` argument) that is not the `systemName` in the synced `system-properties/config.json`, Ignition rewrites that file on every start. Set the name in Git to match, for example with a [JSON patch](./json-patches.md).
- **A hand-written `config.json` leaves out settings.** The first save on the gateway writes the defaults out, such as `"readOnly": false`. Copy the gateway's version of the file to Git once.
- **The config in Git comes from an older Ignition version.** The gateway runs with it and reports no drift, but the first save of a resource writes the settings that the newer version added. Copy the gateway's version of the file to Git once.
- **Git contains files that belong to one gateway.** Outside `config/resources/`, Ignition keeps state that it rewrites itself, such as `config/com.inductiveautomation.historian/replication/identity/` in Ignition 2027 and `config/ignition/tags/valueStore.idb`. Keep these files out of Git: a sync would also replace the gateway's own state. Map `config/resources` instead of `config`, or add the paths to `excludePatterns`.

## Ignore files

`driftIgnorePatterns` skips files that you expect to change on the gateway. They are still synced. Patterns match the destination path, like `excludePatterns`.

```yaml
spec:
  sync:
    defaults:
      driftIgnorePatterns:
        - "config/resources/core/ignition/system-properties/**"
```

Patterns in a profile add to the defaults. To turn drift detection off, use `"**"`.

Changing the patterns changes the profile, so the agent syncs again and overwrites hand edits to synced files.
