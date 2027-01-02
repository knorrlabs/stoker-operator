# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/), and this project adheres to [Semantic Versioning](https://semver.org/).

> **Upgrading?** See the [Upgrading guide](https://knorrlabs.github.io/stoker-operator/upgrading) for the version policy, Kubernetes compatibility matrix, the CRD-on-`helm upgrade` caveat, and GitOps / ArgoCD specifics.

## [Unreleased]

### Fixed

- **A gateway no longer stays on its old commit in the `GatewaySync` after a successful sync.** When many gateways finished at the same moment, an agent could give up after three conflicting status writes and did not try again until its status next changed. Agents now write only their own entry in the shared status ConfigMap, so they no longer conflict, and a write that fails for another reason is retried on the next check

## [v0.10.0] - 2027-01-02

Drift detection release. Stoker now reports when synced files change on a gateway, a gateway recovers by itself from a failed first-boot scan, and an unreachable Git server no longer holds up the controller. No breaking changes. The CRD gains optional fields only, and `helm upgrade` applies them; with `crds.enabled=false`, apply the new CRD yourself. Running gateways start checking for drift once their pods are recreated with the new agent image.

### Added

- **Drift detection.** The agent now reports synced files that someone edited or deleted on a gateway, and files added by hand to synced projects. Drift shows in `kubectl get gs` (`3/3 synced (1 drifted)`), a new `DriftDetected` condition, `status.discoveredGateways[].drift`, `DriftDetected` and `DriftResolved` events, the `stoker_controller_gateway_drifted_files` and `stoker_agent_drifted_files` metrics, and a `StokerGatewayDrifted` alert. It never reverts a file and does not affect `Ready`. Skip files with the new `driftIgnorePatterns` field in `spec.sync.defaults` or a profile. See the [Drift Detection guide](https://knorrlabs.github.io/stoker-operator/guides/drift-detection) (#338, #366)

### Fixed

- **A gateway no longer stays in `Error` after a failed first-boot scan.** If the scan after the post-commission re-sync failed, the agent treated the commit as already synced and did not try again until the next commit, even after the gateway was restarted. It now retries with the usual backoff (#341)
- **A scan rejected with HTTP 403 now says what to do.** Ignition's first boot resets the gateway's API permissions, and the gateway loads the synced ones only after a restart. The sync error and [Troubleshooting](https://knorrlabs.github.io/stoker-operator/reference/troubleshooting#the-api-key-gets-http-403) now say so (#340, #341)
- **An unreachable Git server no longer stalls the controller.** For `git://` and SSH URLs, the 30-second limit on resolving a ref did not cover opening the connection, which could hang for over two minutes and hold up a reconcile worker (#341)
- **A brief Git outage no longer delays the controller's retry by minutes.** Pod and ConfigMap events that arrived during the outage each counted as another failure, so the first retry could wait two minutes or more instead of 30 seconds. Failures before the scheduled retry no longer count (#341)

### Known Issues

Drift can be reported although nobody meant to change anything. It is only a report: Stoker changes nothing on the gateway because of it. The [Drift Detection guide](https://knorrlabs.github.io/stoker-operator/guides/drift-detection#changes-you-did-not-make) explains how to clear each case:

- The gateway container's name (the `-n` argument) differs from `systemName` in the synced `system-properties/config.json`, so Ignition rewrites the file on every start
- A `config.json` in Git leaves out settings, or comes from an older Ignition version, and someone saves that resource on the gateway. Ignition then writes the missing settings
- Git contains files that belong to one gateway, such as `config/com.inductiveautomation.historian/replication/identity/` in Ignition 2027, which Ignition rewrites itself

### Security

- OpenTelemetry Go v1.48.0 (indirect) for CVE-2026-162186, CVE-2026-162188 and CVE-2026-162195 (#358, #359)

### Documentation

- The rules for how a pull request title sets its label and release notes section are in `CONTRIBUTING.md` (#365)

### Dependencies

- go-git v5.19.5 (#342), `golang.org/x/crypto` v0.62.0 (#325), `tidwall/sjson` v1.2.13 (#362)
- Ginkgo v2.40.3 (#347, #349, #355, #356, #360, #363), Gomega v1.47.5 (#345, #348, #350, #354, #357, #361, #364), golangci-lint-action v10 (#352)
- TypeScript 7.1 for the documentation site (#346), lock file maintenance (#353)

### Infrastructure

- Only people with write access can start the end-to-end tests with a `/test-e2e` comment, and pull request labels work again (#337)
- Three causes of random end-to-end test failures are fixed (#351)

## [v0.9.1] - 2026-12-23

Security rebuild of v0.9.0. The v0.9.0 release workflow stopped at its image scan, which found BusyBox CVE-2026-124747 in the agent image, so v0.9.0 was never published. Upgrade from v0.8.4 straight to v0.9.1; every v0.9.0 entry below applies.

### Fixed

- **The agent image installs patched Alpine packages at build time.** The image runs `apk upgrade` before installing its packages, so a fix that Alpine ships between base-image refreshes reaches the image on the next build. This clears BusyBox CVE-2026-124747 (`busybox`, `busybox-binsh` and `ssl_client` 1.38.0-r9 to r13)

### Dependencies

- `k8s.io/utils` (#331), Ginkgo v2.38.0 (#333, #336), Gomega v1.45.1 (#335), golangci-lint v2.16.0 (#332), lock file maintenance (#334)

## [v0.9.0] - 2026-12-16 [not published]

Status-latency and webhook-correctness release. A finished sync reaches the GatewaySync without waiting for the next poll, a webhook that repeats a branch name re-resolves the branch, an optional mapping whose source disappears no longer fails the sync, orphan cleanup no longer deletes files that Ignition writes itself, GitHub push webhooks are supported, and three chart settings that silently broke sidecar injection now work. The chart now manages the GatewaySync CRD, so `helm upgrade` keeps it current; existing releases need a one-time ownership step on their first upgrade. The release images clear every fixable HIGH and CRITICAL vulnerability: the agent image moves to Alpine 3.25, and `golang.org/x/net` is updated for GO-2026-7051. No CRD schema changes.

### Breaking Changes

- **The chart renders the `GatewaySync` CRD from `templates/` instead of `crds/`,** so `helm upgrade` now applies CRD schema changes. On the first upgrade of an existing release, Helm refuses to adopt the CRD it did not create and fails with `invalid ownership metadata`. Run that upgrade with `helm upgrade --take-ownership` (Helm 3.17 or later), or first add the Helm ownership metadata to the CRD; see the [Upgrading guide](https://knorrlabs.github.io/stoker-operator/upgrading#one-time-migration-helm-takes-ownership-of-the-crd). New values: `crds.enabled` (default `true`; set `false` to manage the CRD yourself) and `crds.keep` (default `true`, so `helm uninstall` keeps the CRD and every `GatewaySync`) (#182)

### Fixed

- **GitHub push webhooks work.** A push payload carries `refs/heads/<branch>`, which the receiver used to store verbatim, pinning the GatewaySync to a ref it could not resolve until the annotation was removed by hand. The receiver now shortens `refs/heads/x` and `refs/tags/x` to `x` for every payload format, and a push re-resolves only the ref the GatewaySync tracks: pushes to other branches or tags, and deleted refs, return `200` with `{"accepted": false}` and leave the CR unchanged. The controller also resolves an already stored fully qualified ref by its short name, so stuck CRs recover on upgrade (#309)
- **Chart settings no longer break sidecar injection.** `webhook.port` is now passed to the controller as the new `--webhook-port` flag, so the webhook listens on the port the Service targets. With `networkPolicy.enabled`, the policy now allows the webhook port from any source and the receiver port when the receiver is enabled. With `certManager.enabled=false`, the new `webhook.certSecretName` and `webhook.caBundle` values supply your own certificate, and the render fails if either is missing. The chart also renders valid YAML with `webhook.enabled=false` and metrics enabled (#310)
- **Orphan cleanup deletes only files Stoker synced.** Cleanup used to delete every file under a mapping's destination that was not in Git, including state Ignition writes itself, such as `config/local/`, `config/resources/local/` and `config/ignition/tags/valueStore.idb`. A destination that ended in `/` was not cleaned at all. The agent now records each sync's files in `.stoker-sync-manifest.json` in the gateway data directory, and deletes a file only if the previous sync wrote it and it is no longer in Git. Dry-run uses the same rule. The first sync after upgrading records the list and deletes nothing, so delete files removed from Git before the upgrade by hand once (#300, #304)
- **An optional mapping whose source is gone is skipped.** If every file under a non-`required` mapping's `source` is deleted from git, the agent now leaves that mapping out of the plan instead of failing with `lstat ...: no such file or directory`. Nothing under its destination is deleted, so files it synced earlier stay on the gateway until you remove them. A `required: true` mapping still fails the sync (#305, fixes #301)
- **Gateway status no longer lags up to 60 seconds.** The controller now reconciles when an agent writes its `stoker-status-{crName}` ConfigMap, so `AllGatewaysSynced`, `Ready` and the gateway metrics update as soon as a sync finishes instead of on the next periodic requeue (#306, fixes #302)
- **A webhook that repeats a branch name re-resolves the branch.** The webhook receiver now refreshes `stoker.io/requested-at` on every request, including one that repeats the current ref, and the controller skips its ref-resolution cache once for each new `requested-at`. A webhook for a branch that moved now reaches the new commit immediately. Previously a repeated ref returned "ref already set" without touching the CR, and the move waited for the next poll (#307, fixes #303)

### Changed

- `stoker.io/requested-at` is now written as RFC 3339 with nanoseconds (for example `2026-11-29T17:53:44.123456789Z`), so two requests in the same second are distinguishable (#307)
- A repeated ref still returns `202 Accepted`, but the response no longer includes `"message": "ref already set"`. Callers that check only the status code are unaffected (#307)

### Dependencies

- Kubernetes libraries v0.37.4 (`api`, `apimachinery`, `client-go`) and controller-runtime v0.25.3 (#237, #316, #329)
- Release images build with the Go 1.27 image (#234), and the agent image uses Alpine 3.25, which ships patched BusyBox and OpenSSL packages (#324)
- `golang.org/x/net` v0.64.0 for GO-2026-7051, with `golang.org/x/crypto` v0.60.0 (#322)
- go-git v5.19.4 (#253, #321), `golang-jwt/jwt` v5.4.0 (#318), `cel-go` v0.30.0 (indirect, #254), `prometheus/client_golang` v1.25.0 (#262), `doublestar` v4.10.7 (#248, #298, #299), `tidwall/sjson` v1.2.12 (#296, #297, #323)
- Ginkgo v2.36.0 (#241, #320, #327), Gomega v1.45.0 (#247, #328), golangci-lint v2.15.0 (#250), Trivy v0.77.0 (#319)
- Documentation site dependencies (#293), trusted GitHub Actions (#294), lock file maintenance (#295, #308, #317, #326)

### Infrastructure

- Release images are scanned with Trivy, and a release fails on fixable High or Critical vulnerabilities. A weekly scan covers the latest released images (#290)
- Scan and release runs print a per-severity Trivy summary (#291)
- Pull requests are labelled from their Conventional Commit title, which groups the generated release notes (#292)

## [v0.8.4] - 2026-11-19

Security and status-accuracy release. The controller no longer reports a gateway as synced on the strength of a status entry left behind by a previous pod, or while the gateway is still on an older commit. No CRD or chart changes.

### Fixed

- **Stale gateway status is ignored.** The `stoker-status-{crName}` ConfigMap is keyed by pod name, so a pod recreated under the same name (a StatefulSet restart, for example) used to inherit its predecessor's `Synced` entry until its own agent reported. The controller now ignores any entry whose `lastSyncTime` is before the current pod's `creationTimestamp`, and any entry for a pod discovered without a `stoker-agent` sidecar. Such gateways show `Pending` (or `MissingSidecar`) until their agent reports (#186, #275)
- **`AllGatewaysSynced` now requires the desired commit.** A gateway counts as synced only when its agent reports `Synced` *and* its `syncedCommit` matches `status.lastSyncCommit`. While an agent catches up after a new commit, the condition reads, for example, `0/1 synced (1 on an older commit)` instead of `True`, so `Ready` no longer flips to `True` before every gateway has the new config. The `stoker_controller_gateways_synced` metric follows the same rule (#275)

### Security

- **`golang.org/x/crypto` updated to v0.59.0** for [GO-2026-5932](https://pkg.go.dev/vuln/GO-2026-5932) (#276)
- **OpenTelemetry Go updated to v1.47.0**: `otel`, `otel/trace` and `otel/sdk` for [GHSA-q7gw-24fr-5p69](https://github.com/advisories/GHSA-q7gw-24fr-5p69) (#279, #280), and the OTLP trace exporters (`otlptrace`, `otlptracegrpc`, indirect through the Kubernetes libraries) from v1.40.0 for [GO-2026-6505](https://pkg.go.dev/vuln/GO-2026-6505), which govulncheck reports as reachable (#286)
- **`cel-go` updated to v0.29.2** for [GHSA-gcjh-h69q-9w9g](https://github.com/advisories/GHSA-gcjh-h69q-9w9g). Merged after v0.8.3 was tagged, so this is the first release that ships it (#239)
- Release images build with Go 1.26.11; `govulncheck -mode=binary` reports no vulnerabilities in the controller or agent binaries

### Infrastructure

- `tidwall/sjson` v1.2.9 (#278)
- Renovate: dropped a dead indirect-gomod rule and documented the Renovate/Dependabot split (#238)
- Documentation site dependencies updated to v19.3.1 (#242, #267)

### Known issues

Both are present in v0.8.3 and earlier. The second is fixed in the release after v0.8.4 (#305); the first is still open.

- **Orphaned files are not removed under a mapping destination that ends in `/`** (for example `destination: "projects/"`, as in `config/samples`). Files deleted from git stay on the gateway; delete them on the gateway by hand. **Do not remove the trailing slash as a workaround.** An earlier version of this note recommended it. Without the slash, orphan cleanup deletes every file under the destination that is not in Git, including state Ignition writes itself, such as `config/local/`, `config/resources/local/` and `config/ignition/tags/valueStore.idb`. If you already removed the slash from a destination that Ignition also writes to, restore it and check the gateway for lost runtime state, restoring from a gateway backup if needed. A fix that removes only files Stoker previously synced is tracked in [#300](https://github.com/knorrlabs/stoker-operator/issues/300)
- **An optional mapping whose source directory disappears from the repo fails the sync.** If every file under a non-`required` mapping's `source` is deleted, git drops the directory and the agent fails with `lstat ...: no such file or directory`, backing off until the directory exists again. Workaround: keep a placeholder file (for example `.gitkeep`, which the default `excludePatterns` skip) in mapped source directories. Fixed in the release after v0.8.4 (#305)

## [v0.8.3] - 2026-09-13

Dependency release. No functional or API changes.

### Changed

- **Kubernetes libraries updated to v0.37** (`client-go`, `api`, `apimachinery`), moving the officially supported API server range to 1.36 through 1.38. See the [compatibility matrix](https://knorrlabs.github.io/stoker-operator/upgrading#kubernetes-version-compatibility) (#228)

- `google.golang.org/grpc` 1.83.2 (#235) and `github.com/prometheus/client_golang` v1.24.1 (#233)

### Infrastructure

- Ginkgo/Gomega v1.43.0 (#229), `colord` 2.10.0 in the documentation site (#236)
- CodeQL scanning restored for Go and Actions (#232), and three workflows now declare explicit `contents: read` permissions (#231)

## [v0.8.2] - 2026-09-04

Documentation dependency security release. No functional or API changes: the controller, the agent, and the chart behave exactly as in v0.8.1. Nothing under `docs/` is built into the operator or agent images.

### Security

- **Documentation site dependencies updated**, closing 63 of the 65 advisories open against `docs/package-lock.json`. `serialize-javascript`, `sharp`, and `uuid` needed `overrides` to move past the versions Docusaurus pins. The two that remain are both `image-size@2.0.2` ([GHSA-w3rx-r6r6-pgpr](https://github.com/advisories/GHSA-w3rx-r6r6-pgpr), [GHSA-5p2g-fcmc-qvqq](https://github.com/advisories/GHSA-5p2g-fcmc-qvqq)), which has no patched release published. It arrives through `@docusaurus/mdx-loader`, reads only image files committed to this repo, and runs at build time (#226)

### Infrastructure

- The documentation site now requires Node >= 20.9.0, up from >= 18.0, because `sharp` 0.35 and `serialize-javascript` 7 both do. CI already builds on Node 24 (#226)

## [v0.8.1] - 2026-09-04

Dependency security release. No functional or API changes: the controller, the agent, and the chart behave exactly as in v0.8.0.

### Security

- **`golang.org/x/crypto` updated to v0.56.0**, picking up fixes for CVE-2026-46595, CVE-2026-56854, CVE-2026-56855, and CVE-2026-78662. Both binaries reach this package through go-git's SSH transport (#218)

### Infrastructure

- go-logr v1.4.4 (#221), Ginkgo v2.32.1 (#223), and golangci-lint v2.13.2 (#224)
- Documentation site dependencies updated to v19.2.8 (#220)
- The sunset Go Report Card badge is gone from the README (#225)

## [v0.8.0] - 2026-09-04

Controller availability release. The chart now defaults to a highly available controller so the pod-injection webhook keeps an endpoint while a node drains, closing the window where a gateway pod is admitted with no `stoker-agent` sidecar and then silently serves stale config. `failurePolicy` and an object selector are configurable for the first time, so fail-closed injection is now possible from downstream values.

### Breaking Changes

- **The chart defaults to two controller replicas and creates a PodDisruptionBudget.** A `helm upgrade` from v0.7.x adds a second controller pod and a `PodDisruptionBudget` (`maxUnavailable: 1`) that did not exist before. The PDB participates in voluntary node drains, so a cluster that drains nodes on a schedule will see the controller respected as a disruption target. Leader election already gates reconciliation, so the second replica is a warm standby rather than a second active controller. To keep the old behaviour, set `replicaCount: 1` and `podDisruptionBudget.enabled: false` (#219)
- **Default pod anti-affinity is applied to the controller.** The rule is `preferredDuringSchedulingIgnoredDuringExecution`, so both replicas still schedule on a single-node cluster such as kind. Override `affinity` to change or remove it (#219)

### Added

- **`webhook.failurePolicy`** makes the pod-injection webhook's failure mode configurable. It stays `Ignore` by default for compatibility. Setting `Fail` makes a sidecar-less gateway pod impossible rather than merely unlikely, and should be paired with `replicaCount` >= 2 and a narrow `webhook.objectSelector` (#215)
- **`webhook.objectSelector`** limits which pods the webhook is consulted for, which is what makes `failurePolicy: Fail` safe to turn on. Note it matches pod **labels**: the `stoker.io/inject` opt-in is an annotation and cannot be selected on, so give managed gateways a dedicated label. An example is in `values.yaml` (#215)
- **`podDisruptionBudget`** values (`enabled`, `minAvailable`, `maxUnavailable`) for the controller (#215)

### Security

- **go-git updated to v5.19.2**, picking up hardening against worktree operations following symlinks and against malicious reference names writing outside the reference storage (#210)
- **`qs` forced to 6.16.0** in the documentation site, closing an array-limit bypass that `body-parser` and `express` pinned below the fix (#214)

### Fixed

- The quickstart and the `GatewaySync` sample manifest pointed at the pre-rename `ia-eknorr` account and resolved only through GitHub's redirect. They now reference `etknorr` directly (#212)
- The quickstart's Explore step described a commissioning wizard that never appears, because the documented values file auto-commissions the gateway. It now retrieves the generated admin password and states the real sync timing (#212)

### Infrastructure

- Renovate no longer automerges anything. Every dependency change lands through a reviewed pull request, releases are held for seven days before they are eligible, and majors require dashboard approval. Shared policy lives in [knorrlabs/renovate-config](https://github.com/knorrlabs/renovate-config) (#213)

## [v0.7.0] - 2026-06-23

Organization migration to **knorrlabs**. No functional changes — runtime behavior is identical to v0.6.1. This release re-homes the Go module, container images, and Helm chart under the new org so consumers no longer depend on the `ia-eknorr` GitHub redirect.

### Changed

- **Go module path** is now `github.com/knorrlabs/stoker-operator` (was `github.com/ia-eknorr/stoker-operator`). The module path is part of a module's identity, so **pre-v0.7.0 tags do not resolve on the new path** — `go get github.com/knorrlabs/stoker-operator@v0.6.1` fails the module-path-mismatch check. Use v0.7.0 or later. Consumers that cannot upgrade immediately can bridge temporarily with `go mod edit -replace github.com/ia-eknorr/stoker-operator=github.com/knorrlabs/stoker-operator@v0.7.0` (the `-replace` is inert without a matching `require github.com/ia-eknorr/stoker-operator` line).
- **Container images** now publish to `ghcr.io/knorrlabs/stoker-operator` and `ghcr.io/knorrlabs/stoker-agent`. The chart's `image.repository` / `agentImage.repository` defaults and the webhook's built-in default agent image are updated to match.
- **Helm chart** now publishes to `oci://ghcr.io/knorrlabs/charts/stoker-operator`.

## [v0.6.1] - 2026-06-12

A correctness, security, and observability hardening release. No new features, CRD changes, or breaking changes; safe to upgrade in place from v0.6.0.

### Security

- **Constant-time webhook token comparison**: the webhook receiver's bearer-token check now runs in constant time, closing a timing oracle that could leak the configured token byte by byte (#155).
- **Git token no longer persisted to disk**: the native git client stops writing the credential-bearing URL into `.git/config`. Fetches use the auth URL directly and the persisted `origin` remote is rewritten to its credential-free form (#154).
- **GitHub App token exchange is bounded by a timeout**: the controller's HTTP call to exchange the App PEM for an installation token previously ran under a deadline-free context and could hang indefinitely; it now has an explicit timeout (#150).

### Fixed

- **Controller data race under concurrent reconciles**: with `MaxConcurrentReconciles: 5`, two GatewaySync CRs reconciling at once could trigger a concurrent map-write panic on the reconciler's shared token-cache and backoff maps. Access is now synchronized (#150).
- **RBAC no longer revoked on transient pod-List failures**: a failed pod List could silently rewrite an agent RoleBinding's subjects to `default`, stripping permissions from live agents. The reconciler now treats the List error as retryable instead of acting on an empty result (#150).
- **Pods without a profile annotation use the documented default**: pods missing the `stoker.io/profile` annotation crash-looped despite the CRD documenting a `default-profile` fallback; the fallback now applies as specified (#152).
- **Concurrent syncs no longer corrupt the staging directory**: the post-commission goroutine and the watcher loop could run overlapping syncs sharing one staging directory and mutually `RemoveAll` each other's files. Syncs are now serialized (#152).
- **Atomic live-file writes**: files are written via temp-file-and-rename instead of truncate-in-place, so a killed agent can no longer leave half-written SCADA config for the gateway to scan (#152).
- **Commit-SHA refs clone correctly**: a commit-SHA ref produced an invalid `git clone --branch <sha>` that broke the initial clone permanently; SHA refs now use init, fetch, then checkout (#154).
- **Failed post-sync scan retries**: a failed post-sync scan left the gateway in `Error` with no retry until the next commit. The agent now returns an error so the existing backoff retries it (#158).
- **Webhook receiver runs on every replica**: the receiver previously ran only on the leader, so a share of webhooks reached replicas that returned connection-refused behind the Service. It now serves on all replicas, and injector port/TLS fallbacks are aligned with the CRD defaults (#155).

### Changed

- **`MissingSidecar` event fires only on transition**: it was re-emitted every 60s indefinitely; it now fires only when a gateway enters the missing-sidecar state (#156).
- **Per-gateway metrics are cleaned up on pod deletion**: metric series for a gateway are removed when its pod is deleted instead of outliving it forever (#156).
- **Ignition API key is read per request**: the agent re-reads the key from its mount on each request, so Secret rotation takes effect without a pod restart (#156).
- The agent now flushes its event recorder before exiting on error (#156).
- Removed a dead go-git auth code path that implied a token-delivery channel which does not exist (#152).

### Documentation

- Corrected the architecture docs: GitHub App tokens are delivered via Secret, not ConfigMap, and references to the vestigial `stoker-changes` ConfigMap and the never-implemented ref-override annotation constant were removed (#151).

### Tests

- Added coverage for the previously-untested Ignition client (scan ordering, `PortCheck` semantics) and the designer-session policy matrix. Coverage: ignition 0 to 81%, agent 20 to 46%, git 30 to 42% (#160).

### Infrastructure

- **Chart hygiene**: `priorityClassName` passthrough, consistent port naming, and a load-bearing-name comment on the agent ClusterRole (#159).
- `make e2e` now falls back to loading images from an archive when `kind load docker-image` fails against Docker's containerd image store (#153).

## [v0.6.0] - 2026-05-24

### Security

- **Sync engine rejects symlink sources** — `copyFile` now `Lstat`s the source before opening it and returns an error when the source is a symlink. Previously a commit in a synced repo could include a symlink (e.g. `config/creds.txt -> /etc/stoker/git-credentials`) and a profile mapping that referenced it, causing the agent to follow the symlink and copy mounted credentials into the gateway data directory.

### Removed

- **`stoker.io/agent-image` pod annotation** — the pod-annotation tier of agent image resolution is removed. The annotation let any pod author in an injection-enabled namespace specify an arbitrary container image, which the mutating webhook would then inject as a sidecar — bypassing cluster image-policy admission controllers. Agent image is now resolved only from `spec.agent.image` on the GatewaySync CR or the `DEFAULT_AGENT_IMAGE` environment variable.

  **Upgrade impact:** pods that set `stoker.io/agent-image` will continue to be admitted without error, but the annotation is now ignored. The injected agent will use the CR spec or env default instead. If you relied on the override (debug builds, per-pod canary images), move the image into the CR's `spec.agent.image` field or set `DEFAULT_AGENT_IMAGE` on the controller deployment.

## [v0.5.2] - 2026-05-11

### Changed

- Upgraded `sigs.k8s.io/controller-runtime` to `v0.24.0` for Kubernetes v1.36 compatibility — `v0.23.1` was incompatible with `k8s.io/client-go v0.36.0` due to a missing `HasSyncedChecker` implementation in the multi-namespace cache (#112)
- Upgraded Kubernetes libraries to v1.36 (`k8s.io/apiextensions-apiserver`, `k8s.io/apiserver`, `k8s.io/component-base`) (#109, #112)
- Upgraded Go toolchain to v1.26 (#108)
- Dependency updates: `go-git/v5` v5.19.0, `ginkgo/v2` v2.28.3, `gomega` v1.40.0, `golang.org/x/crypto` v0.51.0 (#110, #111, #113, #114)

## [v0.5.1] - 2026-03-05

### Fixed

- **Orphan cleanup skips nested managed roots** — `cleanOrphans` and `computeDryRunDiff` returned `filepath.SkipDir` for any directory not directly under a managed root (e.g. `config/`), preventing traversal into nested destinations like `config/resources/dev/ignition/audit-profile`; orphan files and directories inside them were never deleted (`deleted: 0`); fix adds `isAncestorOfManagedRoot` to allow traversal through intermediate directories, and bubbles up empty directory removal after orphan file deletion (#99, #100)

## [v0.5.0] - 2026-03-01

### Added

- **SSH host key verification** — optional `knownHosts` field on `spec.git.auth.sshKey` references a Secret containing SSH `known_hosts` data; when configured, both the controller (`ls-remote`) and agent (clone/fetch) use strict host key checking instead of `InsecureIgnoreHostKey`; a new `SSHHostKeyVerification` status condition warns when SSH auth is used without `knownHosts`
- **Exponential backoff** — transient git and secret validation errors now back off exponentially (30s → 60s → 120s → 240s → 5min cap) instead of retrying every 30s; backoff resets on success or webhook-triggered reconcile; applies to both controller ref resolution and agent sync loop
- **Graceful shutdown** — agent catches SIGTERM, marks readiness probe as failing immediately, waits up to 15s for any in-flight file sync to complete before exiting; prevents partial file writes when pods are terminated

## [v0.4.10] - 2026-02-28

### Fixed

- **`Ref` column now shows resolved ref** — the `kubectl get gs` `Ref` printer column previously read `spec.git.ref` (written by ArgoCD, lags up to 3 minutes after a promotion); changed to `status.lastSyncRef` so the column reflects the ref the controller actually resolved and synced, updating in seconds after a webhook trigger

## [v0.4.9] - 2026-03-01

### Fixed

- **Stale `requested-ref` annotation** — the controller now clears the `stoker.io/requested-ref` annotation once `spec.git.ref` catches up to the value the webhook set (with `v`-prefix normalization so `v2.2.3` matches `2.2.3`); previously the annotation was never removed, permanently overriding `spec.git.ref` and leaving the controller pinned to an old ref whenever a subsequent promotion's webhook failed silently
- **Idempotent webhook returns 202** — the webhook receiver now returns `202 Accepted` (not `200 OK`) when the requested ref is already set; clients using `successExpression: response.status == 202` (e.g. Kargo) no longer treat idempotent calls as failures

## [v0.4.8] - 2026-03-01

### Added

- **Bearer token auth for webhook receiver** — `webhookReceiver.token` Helm block (parallel to `hmac`); controller reads `WEBHOOK_BEARER_TOKEN` env var and validates `Authorization: Bearer <token>` header; any HTTP client that can set headers can authenticate; if both HMAC and token are configured, either method can authorize a request

## [v0.4.7] - 2026-03-01

### Added

- **Webhook receiver Ingress** — `webhookReceiver.ingress` block in Helm values; creates an Ingress resource exposing the receiver outside the cluster for push-event-driven syncs from Kargo, GitHub, or other external systems; generic annotations/hosts/tls structure works with any ingress controller (ALB, nginx, Traefik)

## [v0.4.6] - 2026-02-28

### Fixed

- **Annotated tag resolution** — `LsRemote` now returns the peeled commit hash (`^{}`) instead of the tag object hash for annotated tags; previously the controller and agent disagreed on the resolved commit, causing an infinite re-sync loop every 30s
- **Root-level file mapping orphan wipe** — `computeManagedRoots` used `filepath.Dir(dst)` for file-type mappings, which collapses to `"."` for root-level destinations (e.g. `.versions.json`); `isUnderManagedRoot` then matched every path, causing orphan cleanup to delete all Ignition runtime files on every sync (internal database, `local` resource collection manifest, OPC-UA keystores) and fault the gateway (#89)

## [v0.4.5] - 2026-02-28

### Fixed

- **`safe.directory` ownership check** — git 2.35.2+ refuses to operate on a repository whose root directory is not owned by the current user; agent pods inherit the Ignition pod's `runAsUser` (e.g. `2003`) but the `/repo` emptyDir mount point is created by Kubernetes as root; fix writes a minimal `.gitconfig` to `/tmp` (which is `$HOME`) with `[safe] directory = *` before any git operation (#87)

## [v0.4.4] - 2026-02-28

### Fixed

- **SSH auth on pods with custom `runAsUser`** — OpenSSH refuses to run when the current UID has no `/etc/passwd` entry; agent pods inherit the Ignition pod's `runAsUser` (e.g. `2003`) which doesn't exist in Alpine's passwd; fix uses an SSH wrapper script in `/tmp` that leverages `nss_wrapper` to inject a minimal passwd entry for the current UID before invoking ssh (#86)

### Changed

- **Agent base image** — added `nss_wrapper` package to `alpine:3.21` image for the SSH passwd fix (#86)

## [v0.4.3] - 2026-02-28

### Changed

- **Native git for agent clone/fetch** — replaced go-git's `CloneOrFetch` with `exec.Command("git", ...)` using `--depth=1` shallow clones; eliminates the OOM kills caused by go-git loading entire pack files into memory during initial clone of large repositories (#85)
- **Agent base image** — replaced `distroless/static-debian12:nonroot` with `alpine:3.21 + git + openssh-client` to provide the native git binary; existing security context (`readOnlyRootFilesystem`, `drop ALL`, `seccompProfile: RuntimeDefault`) is unchanged (#85)

### Fixed

- Agent pod OOMKills on large repositories during initial clone (#85)

### Added

- Writable `/tmp` emptyDir injected into agent sidecar pods; native git requires scratch space for lock files and `known_hosts` under `readOnlyRootFilesystem: true` (#85)

## [v0.4.2] - 2026-02-28

### Added

- **`podAnnotations` and `podLabels`** — Helm values for adding arbitrary annotations and labels to the controller pod (#84)

### Fixed

- **Agent startup probe timeout** — increased `failureThreshold` from 30 → 150 (60s → 5min) to accommodate initial clone of large repositories before the first sync completes (#84)

## [v0.4.1] - 2026-02-28

### Added

- **`{{.PodOrdinal}}` template variable** — StatefulSet replica index sourced from the `apps.kubernetes.io/pod-index` label (K8s 1.27+) with automatic fallback to parsing the trailing integer from the pod name; enables `"{{.GatewayName}}-{{.PodOrdinal}}"` patterns for exact parity with existing systemName conventions (#83)

### Changed

- **Var key validation** — `spec.sync.defaults.vars` and `spec.sync.profiles.*.vars` keys are now validated as Go identifiers (letters, digits, underscores; no dashes) at reconcile time; invalid keys set `ProfilesValid=False` with a clear error message instead of silently failing with a cryptic template parse error at sync time (#83)

## [v0.4.0] - 2026-02-27

### Added

- **Content templating** (`template: true`) — resolve Go template variables (`{{.GatewayName}}`, `{{.PodName}}`, `{{.Vars.key}}`, etc.) inside file **contents** at sync time, without modifying source files in git; binary files (null bytes) are rejected with a clear error (#82)
- **`vars` in `spec.sync.defaults`** — define default template variables shared across all profiles; profile `vars` override per-key (#82)
- **`{{.PodName}}` in TemplateContext** — enables unique system names for StatefulSet replicas with ordinal-suffix pod names (#82)
- **JSON path patches** — per-mapping `patches` blocks that set specific JSON fields at sync time using sjson dot-notation paths; patch values support Go template syntax; `file` field supports doublestar globs; type inference from filesystem when `type` field is omitted (#82)

### Changed

- **GitHub App tokens moved to dedicated Secret** — installation tokens are now written to `stoker-github-token-{crName}` (a controller-managed Secret) and mounted into agent pods; tokens are no longer stored in the metadata ConfigMap (#82)

### Fixed

- Agent now re-syncs when CR profiles change (new patches, vars, or mappings) even if the git commit has not changed; previously a profile change without a new commit was ignored until the next pod restart (#82)

## [v0.3.0] - 2026-02-25

### Breaking Changes

- **Renamed `gateway.apiKeySecretRef`** to `gateway.api.secretName` / `gateway.api.secretKey` — `secretKey` defaults to `"apiKey"` when omitted, reducing boilerplate (#79)
- Gateway port default changed from `8043` to `8088` and TLS default changed from `true` to `false`, matching Ignition Helm chart defaults (#76)
- Webhook receiver disabled by default — enable via `webhookReceiver.enabled: true` in Helm values (#76)

### Added

- **GitHub App authentication** — controller exchanges PEM for short-lived installation tokens with per-CR cache and 5-minute pre-expiry refresh; PEM never leaves controller namespace; supports GitHub Enterprise Server via `apiBaseURL` field (#76)

## [v0.2.0] - 2026-02-24

### Breaking Changes

- **Merged `SyncProfile` into `GatewaySync` CRD** — sync profiles are now embedded at `spec.sync.profiles` instead of a separate CRD; `spec.sync.defaults` provides inheritable baseline settings (#51)
- Removed `deploymentMode` field from sync profile spec (#48)
- Namespace injection label (`stoker.io/injection=enabled`) now optional, disabled by default — injection requires only the `stoker.io/inject: "true"` pod annotation (#64)

### Added

- **Automatic agent RBAC** — controller creates Role/RoleBinding for the agent ServiceAccount in each target namespace (#68)
- **Chainsaw e2e test suite** replacing shell functional tests with declarative Kyverno Chainsaw tests against a real kind cluster (#47, #50)
- **Documentation site** — Docusaurus-based docs with quickstart, guides (multi-gateway, webhook sync, git auth), and CRD reference (#41, #63, #67)

### Fixed

- Controller defers secret validation until after ref resolution, avoiding false errors on public repos (#58)
- Dry-run mode now reports `Synced` status on success instead of staying `Pending` (#59)
- Webhook writes discovered `cr-name` annotation back to pod spec (#60)
- Agent respects profile-level `syncPeriod` from metadata ConfigMap (#61)
- Suppress `NotFound` error log on CR deletion race (#62)

### Changed

- Quickstart: cert-manager moved to prerequisites, added example repo context (#71)
- Cleaned up CI workflow names and e2e trigger strategy (#66)
- Removed stale design docs, scripts, and assets (#70)

## [v0.1.2] - 2026-02-22

### Fixed

- Controller failed to match gateway status from ConfigMap when `stoker.io/gateway-name` annotation was unset, causing gateways to stay `Pending` indefinitely

## [v0.1.1] - 2026-02-22

### Fixed

- Webhook unconditionally mounted a `git-credentials` secret volume even when `spec.git.auth` was nil, causing pods using public repos to get stuck in Init

## [v0.1.0] - 2026-02-22

Initial release — controller + agent sidecar for Git-driven Ignition gateway configuration sync.

### Added

- **GatewaySync CRD** (`stoker.io/v1alpha1`) with git ref resolution via `ls-remote`, polling configuration, gateway connection settings, and embedded sync profiles with declarative source-to-destination file mappings, glob patterns, and template variables
- **Sync agent** with 3-layer architecture (syncengine → agent → ignition): clone/fetch, staged file sync with orphan cleanup, Ignition scan API integration
- **Mutating webhook** for automatic sidecar injection into annotated pods (native sidecar pattern, K8s 1.28+)
- **Gateway discovery** via pod annotations with status aggregation from agent ConfigMaps
- **Webhook receiver** (`POST /webhook/{namespace}/{crName}`) with auto-detection of GitHub release, ArgoCD, Kargo, and generic payloads; HMAC signature validation
- **Designer session detection** with configurable policy (`proceed`, `wait`, `fail`)
- **Dry-run mode** per profile for diffing without writing to gateway
- **Pause support** at defaults and per-profile levels
- **Helm chart** with cert-manager TLS, agent RBAC, configurable agent image, and helm-docs generated README
- **CI/CD**: lint, test, and release workflows; multi-arch Docker image builds (amd64/arm64)
- **Functional test suite** with phased kind cluster tests (phases 02-09)
- Unit tests with envtest for controller and syncengine

[v0.10.0]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.10.0
[v0.9.1]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.9.1
[v0.9.0]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.9.0
[v0.8.4]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.8.4
[v0.8.3]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.8.3
[v0.8.2]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.8.2
[v0.8.1]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.8.1
[v0.8.0]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.8.0
[v0.7.0]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.7.0
[v0.6.1]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.6.1
[v0.6.0]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.6.0
[v0.5.3]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.5.3
[v0.5.2]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.5.2
[v0.5.1]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.5.1
[v0.5.0]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.5.0
[v0.4.10]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.10
[v0.4.9]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.9
[v0.4.8]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.8
[v0.4.7]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.7
[v0.4.6]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.6
[v0.4.5]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.5
[v0.4.4]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.4
[v0.4.3]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.3
[v0.4.2]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.2
[v0.4.1]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.1
[v0.4.0]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.4.0
[v0.3.0]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.3.0
[v0.2.0]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.2.0
[v0.1.2]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.1.2
[v0.1.1]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.1.1
[v0.1.0]: https://github.com/knorrlabs/stoker-operator/releases/tag/v0.1.0
