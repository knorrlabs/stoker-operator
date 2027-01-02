---
sidebar_position: 10
title: Roadmap
description: The path to Stoker v1.0.0, and ideas for later releases.
---

# Roadmap

Stoker has the features planned for v1.0.0. The remaining work is to fix the last reliability gaps, settle the API and its defaults, and test more of Stoker against real Ignition gateways. New features come after v1.0.0.

Version numbers and scope can change. The [changelog](https://github.com/knorrlabs/stoker-operator/blob/main/CHANGELOG.md) records what shipped.

## v0.10.x: Reliability fixes

- Retry a gateway's status update until it succeeds. When many gateways finish at the same moment, an agent can give up after three conflicting writes, and the `GatewaySync` then shows that gateway on its old commit until its next status update
- Fix cases where [drift detection](./guides/drift-detection.md) reports files that nobody changed

## v0.11.0: Final API and defaults

The last planned release with breaking changes. Stricter validation and different defaults can break existing configurations, so they land before v1.0.0.

- Reject invalid configuration when it is applied: more than one Git authentication method or an empty `auth`, an empty `ref`, an invalid or very short `polling.interval`, and absolute or `..` paths in mappings. Today the API server accepts all of these
- Require authentication when the webhook receiver is enabled, unless it is turned off explicitly. Without it, anyone who can reach the receiver can change the Git ref a `GatewaySync` uses
- Decide whether SSH requires `knownHosts` by default. Today Stoker accepts any host key and reports `SSHHostKeyVerification=False`
- Decide what `designerSessionPolicy: wait` and `fail` do when the gateway cannot list its Designer sessions. Today the sync continues
- Document which agent versions work with which controller versions, because running gateways keep their old agent until their pods are recreated

## v1.0.0: Stable API

v1.0.0 adds `stoker.io/v1` with the same fields as `stoker.io/v1alpha1`. Both versions stay available throughout 1.x, so existing `GatewaySync` resources keep working and no conversion webhook is needed. After v1.0.0, breaking changes to the API, chart values, annotations or metrics wait for v2.0.0.

It ships when all of these are true:

- An automated test syncs a real Ignition gateway, on the latest 8.3 release, from first boot through an update, a hand edit and a restart. The end-to-end tests currently use a placeholder container instead of Ignition
- Saving from the Designer, and each `designerSessionPolicy`, has been tested with a real Designer session
- Token, SSH and GitHub App authentication, and a gateway with TLS enabled, have each been tested through a complete sync
- A test with at least 10 gateways on one `GatewaySync` passes, and its results are documented
- An automated test upgrades from the previous minor version while gateways still run the old agent
- A release candidate has run for at least two weeks without a bug that needs a breaking change or puts gateway files at risk

## After v1.0.0

These ideas do not block v1.0.0 and can be added without breaking changes. User feedback sets their order.

**Visibility:**

- A record of each sync with its commit, author, files and result
- Checks that projects and tag providers loaded after a sync, beyond a successful scan
- `AgentReady` and `RefSkew` conditions

**Scale:**

- Watch for new commits instead of polling every 3 seconds
- A separate status ConfigMap per gateway, if the 10-gateway test shows it is needed
- A size limit on the agent's repository volume, and rate limiting for the webhook receiver

**Safety:**

- Sync one project while a Designer has another open
- Back up before a sync and roll back if the scan fails
- A choice of what to do about drift: report, restore or alert
- An approval step, maintenance windows and change freezes for production gateways
- A webhook secret per `GatewaySync`
- Git commit signature verification

**Reach:**

- Module (`.modl`) sync
- An agent for Ignition servers outside Kubernetes
- Audit records sent to external systems
