---
sidebar_position: 4
title: Troubleshooting
description: Diagnose common Stoker problems by symptom, with commands to confirm the cause and fix it.
---

# Troubleshooting

Each section starts from what you see, then gives the cause, a command to confirm it, and the fix.

## Start here

1. Check the GatewaySync:

   ```bash
   kubectl get gs -n <ns>
   ```

2. Read the `STATUS` and `GATEWAYS` columns, then go to the matching section:

   | What you see | Section |
   |---|---|
   | No gateway pod exists | [Gateway pod is never created](#gateway-pod-is-never-created) |
   | Pod stuck in `Init`, `STATUS` says a secret is not found | [Pod stuck in Init with FailedMount](#pod-stuck-in-init-with-failedmount) |
   | `GATEWAYS` shows `(1 missing sidecar)` | [Sidecar not injected](#sidecar-not-injected) |
   | `REF` is empty or stale, and `RefResolved` is `False` | [RefResolved is False](#refresolved-is-false) |
   | `STATUS` is `Profiles invalid` | [STATUS shows "Profiles invalid"](#status-shows-profiles-invalid) |
   | `STATUS` is `Reconciliation paused` | [STATUS shows "Reconciliation paused"](#status-shows-reconciliation-paused) |
   | `STATUS` is `Waiting for gateways to sync` | [Gateways stay at 0/N synced](#gateways-stay-at-0n-synced) |

3. List the Warning events for the GatewaySync. Most failures leave one:

   ```bash
   kubectl get events -n <ns> --field-selector involvedObject.kind=GatewaySync,type=Warning
   ```

## Injection and pod start-up

### Gateway pod is never created

**Symptom:** the StatefulSet exists but has no pod.

**Cause:** the injection webhook rejected the pod. It rejects a pod when it can't find a GatewaySync for it, when the GatewaySync is paused, or when the `stoker.io/profile` annotation names a profile that doesn't exist.

**Confirm:**

```bash
kubectl describe statefulset <name> -n <ns> | grep -i "denied the request"
```

For example: `admission webhook "pod-inject.stoker.io" denied the request: profile 'standard' not found in GatewaySync 'quickstart'`. Other messages:

- `no GatewaySync CR found in namespace '<ns>'`
- `multiple GatewaySync CRs in namespace '<ns>': [<names>] — set annotation 'stoker.io/cr-name' explicitly`
- `GatewaySync '<name>' not found in namespace '<ns>'`
- `GatewaySync '<name>' is paused`

**Fix:** create the GatewaySync, correct the `stoker.io/cr-name` or `stoker.io/profile` annotation, or unpause the GatewaySync. The StatefulSet controller retries pod creation on its own.

### Sidecar not injected

**Symptom:** the gateway pod runs with only the gateway container and no `stoker-agent` init container. `kubectl get gs` shows `GATEWAYS 0/1 synced (1 missing sidecar)`, the `SidecarInjected` condition is `False`, and the GatewaySync has a `MissingSidecar` event.

**Causes:**

- **The webhook was unreachable when the pod was created**, for example because the certificate wasn't ready yet or the controller was down. With the default `webhook.failurePolicy: Ignore`, Kubernetes then creates the pod without the sidecar. If you add your own NetworkPolicies in the controller namespace, keep ingress open on `webhook.port` (default `9443`) for the API server.
- **The pod was created before the operator was installed.** The webhook only acts on pod creation.
- **The annotation is missing or wrong.** The value of `stoker.io/inject` must be exactly `true`, in lowercase.
- **The namespace isn't selected.** If you installed the chart with `webhook.namespaceSelector.requireLabel=true`, the namespace needs the label `stoker.io/injection=enabled`. With the default settings, every namespace except `kube-system` and `kube-node-lease` is selected.

**Confirm:**

1. Check the pod annotations:

   ```bash
   kubectl get pod <pod> -n <ns> -o jsonpath='{.metadata.annotations}'
   ```

2. Check the webhook certificate. `READY` must be `True`:

   ```bash
   kubectl get certificate -n stoker-system
   ```

   With `certManager.enabled=false` there is no Certificate. Check that the Secret in `webhook.certSecretName` exists and that `webhook.caBundle` is the CA that signed it.

3. Check the webhook logs on both controller replicas, because either one can serve a request:

   ```bash
   kubectl logs -n stoker-system -l app.kubernetes.io/name=stoker-operator --prefix --tail=-1 \
     | grep -E "injected stoker-agent sidecar|denied injection"
   ```

4. If you use the namespace label, check it:

   ```bash
   kubectl get namespace <ns> --show-labels
   ```

**Fix:** correct the cause, then delete the pod so the StatefulSet recreates it and the webhook injects the sidecar:

```bash
kubectl delete pod <pod> -n <ns>
```

### Pod stuck in Init with FailedMount

**Symptom:** the gateway pod stays in `Init:0/N`. `kubectl get gs` shows a `STATUS` like `gateway API key secret "gw-api-key" not found: ... (retry in 30s)` or `token secret "git-token" not found: ... (retry in 30s)`.

**Cause:** the agent mounts the Secrets named in the GatewaySync: `spec.gateway.api.secretName` and, for private repositories, the git auth Secret. If one is missing, the kubelet can't start the pod.

**Confirm:**

```bash
kubectl describe pod <pod> -n <ns> | grep -A2 FailedMount
kubectl get gs <name> -n <ns> -o jsonpath='{.spec.gateway.api.secretName}{"\n"}'
```

**Fix:** create the Secret in the GatewaySync's namespace. Store the API key under the key named in `spec.gateway.api.secretKey` (default `apiKey`). The kubelet retries the mount, so the pod starts without being recreated.

If the missing Secret is `stoker-github-token-<crName>`, see [GitHub App token Secret missing](#github-app-token-secret-missing).

### GitHub App token Secret missing

**Symptom:** the gateway pod is stuck in `Init:0/N`, and `kubectl describe pod` shows `FailedMount` with `secret "stoker-github-token-<crName>" not found`.

**Cause:** the controller writes this Secret only after it exchanges the GitHub App's private key for an installation token. If the exchange fails, the Secret never exists.

**Confirm:**

```bash
kubectl get secret stoker-github-token-<crName> -n <ns>
kubectl get gs <name> -n <ns> -o jsonpath='{.status.conditions[?(@.type=="RefResolved")]}{"\n"}'
```

A reason of `GitHubAppExchangeFailed` confirms the cause.

**Fix:**

1. Check the App ID, the Installation ID and the private key.
2. Check that the App has the **Contents: Read** permission and is installed on the repository.
3. Check the controller's clock. The token request is signed with a JWT that is backdated 60 seconds and expires after 10 minutes, so a clock more than about 60 seconds ahead of GitHub, or 10 minutes behind, gets `401`.
4. Once the Secret exists, the kubelet retries the mount. If the pod doesn't start, delete it so it is recreated.

### Agent container keeps restarting

**Symptom:** the `stoker-agent` container restarts repeatedly, or the pod shows `CrashLoopBackOff`.

**Causes and how to confirm:** read the last run's output first:

```bash
kubectl logs <pod> -n <ns> -c stoker-agent --previous
kubectl describe pod <pod> -n <ns>
```

- **Initial clone failed.** The log ends with an `initial clone` error, and the GatewaySync has a `CloneFailed` event `Initial clone failed: ...`. The agent exits and restarts. Fix the repository URL or credentials (see [RefResolved is False](#refresolved-is-false)).
- **Out of memory.** `kubectl describe pod` shows `Last State: Terminated, Reason: OOMKilled` for `stoker-agent`. By default the agent requests 50m CPU and 64Mi memory, with limits of 200m CPU and 256Mi memory. A large repository can exceed 256Mi during the clone. Raise `spec.agent.resources.limits.memory`.
- **Startup probe timed out.** The agent waits for the `stoker-metadata-<crName>` ConfigMap before it clones. If the ConfigMap never appears (for example, the GatewaySync was deleted, or the agent lacks RBAC to read it), the startup probe fails after 5 minutes and the kubelet restarts the container. Check that the GatewaySync exists and see the RBAC cause in [Gateways stay at 0/N synced](#gateways-stay-at-0n-synced).
- **No data volume.** The webhook mounts the pod volume named `data` (Ignition Helm chart) or `ignition-data` into the agent, at the same path the gateway container uses (`/usr/local/bin/ignition/data` with the Ignition chart). If your data volume has another name, the agent has nowhere to write. Rename the volume, and check the `dataPath` field of the agent's `starting agent` log line.

## Git and configuration

### RefResolved is False

**Symptom:** `kubectl describe gs <name>` shows `RefResolved=False` with an error message. In `kubectl get gs`, `REF` is empty (or still shows the last ref that resolved) and `STATUS` doesn't change, because the controller stops before it updates `Ready`.

**Causes:**

- **Wrong repository URL:** check `spec.git.repo` for typos.
- **Authentication failure:** the token, SSH key or GitHub App credentials are wrong or expired.
- **No network path:** the controller pod can't reach the git host. Check network policies and egress rules.
- **The ref doesn't exist:** the branch or tag named in `spec.git.ref` isn't in the remote.
- **SSH host key mismatch:** `knownHosts` is configured and the server's key doesn't match it.
- **GitHub App exchange failed:** the condition reason is `GitHubAppExchangeFailed`. See [GitHub App token Secret missing](#github-app-token-secret-missing) for the checks.

**Confirm:** the controller doesn't log these errors. Read them from the condition and the event:

```bash
kubectl get gs <name> -n <ns> -o jsonpath='{.status.conditions[?(@.type=="RefResolved")].message}{"\n"}'
kubectl get events -n <ns> --field-selector involvedObject.kind=GatewaySync,type=Warning
```

The message has the form `Ref resolution failed (retry in 30s): ref "v9.9.9" not found in remote https://...`. The event (reason `RefResolutionFailed` or `GitHubAppExchangeFailed`) is emitted once, when resolution first fails.

**Fix:** correct the cause. For an SSH host key mismatch, re-scan the host with `ssh-keyscan <host> > known_hosts` and update the Secret.

Consecutive failures back off exponentially: 30s, 60s, 120s, 240s, then a 5-minute cap. An edit to the GatewaySync spec, or a webhook request, triggers an immediate retry, and a webhook request also resets the backoff. If you fix something outside the GatewaySync, such as a Secret or a network policy, the controller retries at the interval in the message. A successful resolution resets the backoff.

### SSHHostKeyVerification is False

**Symptom:** `kubectl describe gs <name>` shows `SSHHostKeyVerification=False` with reason `HostKeyVerificationDisabled`.

**Cause:** SSH key authentication is configured without `knownHosts`, so Stoker accepts any host key. An attacker on the network path can impersonate the git server (a man-in-the-middle attack).

**Fix:** add a `knownHosts` Secret. See [SSH host key verification](../guides/git-authentication.md#verify-the-ssh-host-key-recommended).

### STATUS shows "Profiles invalid"

**Symptom:** `kubectl get gs` shows `STATUS Profiles invalid`, and the GatewaySync has a `ProfilesInvalid` event.

**Cause:** a profile fails validation, for example a `vars` key that contains a dash, an absolute path, or a path with `..`.

**Confirm:**

```bash
kubectl get gs <name> -n <ns> -o jsonpath='{.status.conditions[?(@.type=="ProfilesValid")].message}{"\n"}'
```

The message names the field at fault.

**Fix:** correct the profile. The controller validates again as soon as you save the change.

### STATUS shows "Reconciliation paused"

**Symptom:** `kubectl get gs` shows `STATUS Reconciliation paused`.

**Cause:** `spec.paused` is `true`. The controller stops reconciling, and the webhook rejects new gateway pods for this GatewaySync.

**Fix:** set `spec.paused` to `false`:

```bash
kubectl patch gs <name> -n <ns> --type=merge -p '{"spec":{"paused":false}}'
```

## Sync status

### Gateways stay at 0/N synced

**Symptom:** `kubectl get gs` shows `READY False`, `STATUS Waiting for gateways to sync`, and `GATEWAYS 0/1 synced`, while `RefResolved` is `True`.

**First, rule out normal start-up:** a new gateway reports `Pending` until Ignition finishes commissioning and the agent's post-commission scan succeeds, which takes a few minutes. Wait for `post-commission sync complete` in the agent log. Only `Running` pods are counted, so a pod that is still starting doesn't appear at all. In v0.8.4 and earlier, the controller can also take up to 60 seconds to notice a new agent status; since v0.9.1 it reacts as soon as the agent writes its status.

**Causes and how to confirm:**

1. **The agent can't read its ConfigMap (RBAC).** The agent log shows `RBAC permission denied — agent cannot read metadata ConfigMap`, and the pod doesn't get past `Init`, because the gateway container waits for the agent's startup probe. Check that the agent RoleBinding exists. The controller creates `stoker-agent-<crName>` when `rbac.autoBindAgent.enabled` is `true` (the default):

   ```bash
   kubectl logs <pod> -n <ns> -c stoker-agent --tail=50
   kubectl get rolebinding stoker-agent-<crName> -n <ns>
   ```

   If you disabled automatic RBAC, create the binding yourself:

   ```bash
   kubectl create rolebinding stoker-agent -n <ns> \
     --clusterrole=stoker-agent --serviceaccount=<ns>:<service-account>
   ```

2. **The scan fails.** See [Scan failures](#scan-failures-non-200-response).
3. **The sync fails.** List the sync failures and read the error:

   ```bash
   kubectl get events -n <ns> --field-selector reason=SyncFailed
   ```

   Then see the matching section under [Sync errors](#sync-errors).

### AllGatewaysSynced is False

**Symptom:** the ref is resolved, but the `AllGatewaysSynced` condition is `False`. Its message is the `GATEWAYS` column, for example `0/1 synced (1 on an older commit)`.

**Causes and how to confirm:**

- **On an older commit:** the message ends in `(N on an older commit)`. Those agents report `Synced`, but to a commit other than `status.lastSyncCommit`. This is normal for a few seconds after a new commit. If it persists, the agent is failing to fetch or sync the new commit: check its logs and the agent backoff below.
- **Pod recreated under the same name:** a gateway shows `Pending` even though the status ConfigMap has a `Synced` entry for it, and the controller logs `ignoring gateway status written before the pod was created`. The entry belongs to the previous pod. It clears once the new pod's agent completes its first sync.
- **Agent backoff:** after consecutive git-fetch or sync failures, the agent backs off exponentially: 30s, 60s, 120s, 240s, then a 5-minute cap. While it backs off, it drops incoming sync triggers and increments `stoker_agent_sync_skipped_total{reason="backoff"}`. The log shows `git fetch failed, backing off` or `sync had errors, backing off`. The backoff resets after the next successful sync.
- **Scan failures and sync errors:** see the sections below.

**Confirm:**

```bash
kubectl logs <pod> -n <ns> -c stoker-agent | grep -iE "scan|error|backing off"
kubectl get cm stoker-status-<crName> -n <ns> -o json | jq '.data | map_values(fromjson)'
```

### Scan failures (non-200 response)

**Symptom:** the agent log shows `scan API failed (non-fatal)` with an error such as `scan/projects: after 3 retries: HTTP 401`, and the GatewaySync has a `SyncFailed` event `Sync on <gateway> copied files but scan failed: ...`.

**Cause:** the files are on disk, but the gateway hasn't loaded them. After each sync the agent calls `POST /data/api/v1/scan/projects` and `POST /data/api/v1/scan/config` on `localhost:<spec.gateway.port>`, with the header `X-Ignition-API-Token: <name>:<secret>`. The agent retries with backoff until the scan succeeds.

| Code | Likely cause |
|---|---|
| 401 | The gateway didn't accept the key. Check that the Secret key matches `spec.gateway.api.secretKey` (default `apiKey`), that the value has the form `name:secret` (for example `ignition-api-key:CYCSdRg...`), and that the matching API token resource is in the synced config. |
| 403 | The gateway knows the key but doesn't let it in. See [The API key gets HTTP 403](#the-api-key-gets-http-403). |
| 404 | Something answered on `spec.gateway.port` but doesn't serve `/data/api/v1/scan/*`. Check that the port is the Ignition web server and that the gateway runs Ignition 8.3 or later. |
| 500 | Gateway internal error. Check the Ignition gateway logs. |
| `connection refused` | Wrong `spec.gateway.port`, a TLS mismatch with `spec.gateway.tls`, or the gateway isn't up yet. |

**Fix:** correct the port, TLS setting or API key, then wait for the next retry.

### The API key gets HTTP 403

**Cause:** by default, the gateway API accepts only the security level `Authenticated/Roles/Administrator`. Ignition doesn't let an API key hold a level under `Authenticated/Roles`, and logs `Security level 'Authenticated/Roles' cannot be granted via config and will be ignored`. The key needs a level of its own, and commissioning on first boot resets the permissions that accept it.

**Fix:** sync these three resources from Git:

- `ignition/security-levels`: add a level under `Authenticated`, for example `Authenticated/Stoker`.
- `ignition/security-properties`: add that level to `readPermissions` and `writePermissions`.
- `ignition/api-token/<name>`: give the key that level.

Then stop commissioning from resetting them. Create `/data/commissioning.json` before the first boot, as the values file in the [Quickstart](../quickstart.md#5-deploy-an-ignition-gateway) does. A gateway that skips commissioning doesn't create an admin user, so sync a `user-source` and an `identity-provider` too.

To recover a gateway that has already commissioned, restart it once. The agent has restored the synced permissions on disk, but the gateway loads them only at a restart, because the scan that would load them needs those permissions. If the data directory is on a persistent volume, delete the pod: `kubectl delete pod <pod> -n <ns>`. Without a persistent volume, a new pod commissions again and gets the same error.

If your project comes from [ignition-stack](https://github.com/knorrlabs/ignition-stack), `ignition-stack stoker` writes all of this for you.

## Sync errors

A sync error stops the sync while the agent builds its staging directory, before any file on the gateway changes. The agent records the error in the status ConfigMap and in a `SyncFailed` event.

### Required mapping source missing

**Symptom:** the agent log or a `SyncFailed` event shows `mapping[0]: required source does not exist: services/ignition-blue/projects/`.

**Cause:** a mapping with `required: true` points at a path that doesn't exist at the resolved commit, often because of a typo or a tag that predates the directory.

**Fix:** correct `source` or `spec.git.ref`. Since v0.9.1, a mapping without `required: true` whose source is missing is skipped. In v0.8.4 and earlier, the sync fails with `lstat ... no such file or directory`.

### Type mismatch

**Symptom:**

```text
mapping[0]: type mismatch: spec says "dir" but /repo/config/versions/.versions.json is a file
```

**Cause:** the mapping sets `type`, but the source is the other type (file or directory).

**Fix:** remove `type` so the agent infers it, or set it to match the source: `"file"` for a single file, `"dir"` for a directory.

### Binary file rejected by templating

**Symptom:**

```text
templating config/resources/core/image.png: template=true on binary file is not supported: <data-dir>/.sync-staging/...
```

**Cause:** a mapping with `template: true` matched a binary file (a file that contains null bytes).

**Fix:** split the mapping into one for text files with `template: true` and one for binary files without it, or exclude the binary files:

```yaml
mappings:
  - source: "config/resources/core"
    destination: "config/resources/core"
    type: dir
    template: true
# If the binaries are in a subdirectory:
excludePatterns:
  - "config/resources/core/images/**"
```

### Undefined template variable

**Symptom:**

```text
templating config/system-properties/config.json: resolving template in .../config.json: executing template "...": template: ...: map has no entry for key "siteCode"
```

The quoted template in the message is the whole file content, so the log line can be long.

**Cause:** a `{{.Vars.siteCode}}` expression refers to a key that isn't in `spec.sync.defaults.vars` or the profile's `vars`.

**Fix:** add the key:

```yaml
sync:
  defaults:
    vars:
      siteCode: "site1"   # add the missing key
```

### Template syntax error

**Symptom:**

```text
templating config/some-file.json: resolving template in .../some-file.json: parsing template "...": template: ...: unexpected "}" in operand
```

**Cause:** a file synced with `template: true` has malformed Go template syntax. A common cause is a JSON file whose string values contain `{{`, such as regular expressions or embedded scripts.

**Fix:** escape the braces (`{{"{{"}}` renders as `{{`), or remove `template: true` from the mapping if the file needs no substitution.

### JSON patch: file is not valid JSON

**Symptom:**

```text
patching config/db-connections/connections.json: applying patch to connections.json at "host": file is not valid JSON
```

**Cause:** the patch's `file` glob matched a file that isn't valid JSON, such as a `.properties` file, or a JSON file with a syntax error.

**Fix:** narrow the `file` glob to JSON files, or fix the syntax error in the source file.

### JSON patch: invalid file pattern

**Symptom:**

```text
patching config/resources/<file>: invalid patch file pattern "db-connections/[*.json": ...
```

**Cause:** the `file` field is a malformed glob, for example with an unclosed `[`.

**Fix:** correct the glob. Use `**/*.json` to match recursively, or `*.json` for the mapping's top directory.

### JSON patch: undefined template variable

**Symptom:**

```text
patching config/resources/<file>: resolving patch value for path "host": executing template "{{ .Vars.dbHost }}": ...: map has no entry for key "dbHost"
```

**Cause:** a `set` value refers to `{{ .Vars.dbHost }}`, but `dbHost` isn't in `spec.sync.defaults.vars` or the profile's `vars`.

**Fix:** add the key:

```yaml
sync:
  defaults:
    vars:
      dbHost: "postgres.svc.cluster.local"   # add the missing key
```

## Debug commands

```bash
# GatewaySync status
kubectl get gs -n <ns>
kubectl get gs -n <ns> -o wide  # adds COMMIT, PROFILES, LAST SYNC (when the controller last resolved a new commit)

# Conditions and discovered gateways
kubectl describe gs <name> -n <ns>

# Warning events for GatewaySyncs (RefResolutionFailed, ProfilesInvalid, SyncFailed, MissingSidecar, CloneFailed, DesignerSessionsBlocked)
kubectl get events -n <ns> --field-selector involvedObject.kind=GatewaySync,type=Warning

# Recent events in the namespace
kubectl get events -n <ns> --sort-by=.lastTimestamp | tail -20

# Agent sidecar logs
kubectl logs <pod> -n <ns> -c stoker-agent --tail=50

# Controller logs from both replicas (webhook requests can reach either one)
kubectl logs -n stoker-system -l app.kubernetes.io/name=stoker-operator --prefix --tail=50

# The controller leader, which logs reconciles
kubectl get lease a86165bb.stoker.io -n stoker-system -o jsonpath='{.spec.holderIdentity}{"\n"}'

# What the controller sent to the agent
kubectl get cm stoker-metadata-<crName> -n <ns> -o yaml

# What the agent reported back (sync status, files changed count, scan result, errors)
kubectl get cm stoker-status-<crName> -n <ns> -o json | jq '.data | map_values(fromjson)'

# GitHub App token Secret (controller-managed)
kubectl get secret stoker-github-token-<crName> -n <ns>

# Webhook certificate status
kubectl get certificate -n stoker-system

# Sidecar injection on a pod
kubectl get pod <pod> -n <ns> -o jsonpath='{.spec.initContainers[*].name}{"\n"}'
```
