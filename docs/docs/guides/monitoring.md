---
sidebar_position: 6
title: Monitoring
description: Prometheus metrics, alerts and Grafana dashboards for Stoker.
---

# Monitoring

Both the controller and the agent sidecar expose Prometheus metrics. This guide covers the available metrics, how to enable scraping and alerting, and the pre-built Grafana dashboards.

## Metrics overview

### Controller metrics

The controller exposes metrics over HTTPS on port `metrics.service.port` (default 8443), the controller-runtime metrics endpoint. The chart passes `--metrics-bind-address`; the binary's own default disables metrics. A `ServiceMonitor` scrapes them.

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `stoker_controller_reconcile_duration_seconds` | Histogram | `name`, `namespace` | Time spent in each reconcile loop |
| `stoker_controller_reconcile_total` | Counter | `name`, `namespace`, `result` | Total reconciles by result (`success`, `requeue`, `error`) |
| `stoker_controller_ref_resolve_duration_seconds` | Histogram | `name`, `namespace` | Time to resolve a git ref via `ls-remote` |
| `stoker_controller_gateways_discovered` | Gauge | `name`, `namespace` | Number of gateway pods found for a CR |
| `stoker_controller_gateways_synced` | Gauge | `name`, `namespace` | Number of gateways reporting Synced status at the desired commit |
| `stoker_controller_cr_ready` | Gauge | `name`, `namespace` | Whether the CR is in Ready condition (1/0) |
| `stoker_controller_cr_info` | Gauge | `name`, `namespace`, `git_repo`, `git_ref`, `auth_type`, `polling_interval` | Info metric (always 1) for PromQL joins |
| `stoker_controller_cr_paused` | Gauge | `name`, `namespace` | Whether `spec.paused` is set (1/0). Profile-level `paused` is not reflected. |
| `stoker_controller_condition_status` | Gauge | `name`, `namespace`, `type` | Per-condition status (1=True, 0=False) |
| `stoker_controller_gateway_sync_status` | Gauge | `name`, `namespace`, `gateway` | Per-gateway sync state (0=Pending, 1=Synced, 2=Error, 3=MissingSidecar) |
| `stoker_controller_gateway_last_sync_timestamp_seconds` | Gauge | `name`, `namespace`, `gateway` | Unix timestamp of the last agent sync per gateway |
| `stoker_controller_gateway_drifted_files` | Gauge | `name`, `namespace`, `gateway` | Files on each gateway that differ from its last sync. Absent until the agent has checked. See [Drift Detection](./drift-detection.md). |
| `stoker_controller_gateways_missing_sidecar` | Gauge | `name`, `namespace` | Count of gateways without the stoker-agent sidecar |
| `stoker_controller_github_app_token_expiry_timestamp_seconds` | Gauge | `app_id`, `installation_id` | Unix timestamp when the cached GitHub App token expires |
| `stoker_webhook_receiver_requests_total` | Counter | `source`, `status_code` | Webhook receiver requests. `source` is `github`, `argocd`, `kargo`, `generic`, or `unknown` for requests rejected before parsing (bad body, 401). `status_code` is `202`, `400`, `401`, `404` or `500`. |
| `stoker_webhook_injector_injections_total` | Counter | `namespace`, `result` | Sidecar injection webhook calls by pod namespace. `result` is `injected` or `skipped` (no `stoker.io/inject: "true"`, or already injected). Denied admissions are not counted. |

The controller also exports controller-runtime's built-in metrics.

### Agent metrics

Each agent sidecar exposes metrics on port 8083 (plain HTTP) from a standalone Prometheus registry. A `PodMonitor` scrapes them.

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `stoker_agent_sync_duration_seconds` | Histogram | `profile` | File sync operation duration |
| `stoker_agent_sync_total` | Counter | `profile`, `result` | Total syncs by result (`success`, `error`) |
| `stoker_agent_files_changed` | Gauge | `profile` | Files changed in the last successful sync (added + modified + deleted) |
| `stoker_agent_files_added` | Gauge | `profile` | Files added in the last successful sync |
| `stoker_agent_files_modified` | Gauge | `profile` | Files modified in the last successful sync |
| `stoker_agent_files_deleted` | Gauge | `profile` | Files deleted in the last successful sync |
| `stoker_agent_git_fetch_duration_seconds` | Histogram | `operation` | Git clone/fetch duration (`clone` or `fetch`) |
| `stoker_agent_git_fetch_total` | Counter | `operation`, `result` | Total git operations by result |
| `stoker_agent_scan_duration_seconds` | Histogram | none | Ignition scan API call duration |
| `stoker_agent_scan_total` | Counter | `result` | Total scan calls by result |
| `stoker_agent_designer_sessions_blocked` | Gauge | none | Whether sync is blocked by designer sessions (1/0) |
| `stoker_agent_designer_sessions_active` | Gauge | none | Count of active Ignition Designer sessions |
| `stoker_agent_last_sync_timestamp_seconds` | Gauge | none | Unix timestamp of the last successful sync |
| `stoker_agent_last_sync_success` | Gauge | none | Whether the last sync succeeded (1/0) |
| `stoker_agent_sync_skipped_total` | Counter | `reason` | Skipped syncs by reason (`commit_unchanged`, `paused`, `profile_error`, `designer_blocked`, `backoff`) |
| `stoker_agent_drifted_files` | Gauge | `change` | Files that differ from the last sync, by change (`modified`, `missing`, `added`) |
| `stoker_agent_gateway_startup_duration_seconds` | Histogram | none | Time from agent start to gateway becoming responsive |

The agent registry also exports the standard `go_*` and `process_*` collectors.

## Enabling scraping

### ServiceMonitor (controller)

```yaml
serviceMonitor:
  enabled: true
```

This creates a `ServiceMonitor` targeting the controller's HTTPS metrics endpoint. The ServiceMonitor uses `honorLabels: true` so the metric's own `namespace` label (the CR namespace) is preserved rather than being overwritten with the controller pod's namespace.

If your Prometheus uses a label selector, add matching labels:

```yaml
serviceMonitor:
  enabled: true
  labels:
    release: kube-prometheus-stack
```

The controller authorizes each scrape, so Prometheus's ServiceAccount needs `get` on the non-resource URL `/metrics`. kube-prometheus-stack grants this already. For other Prometheus installs, bind the ServiceAccount to the chart's `metrics-reader` ClusterRole (names shown for release `stoker` and a Prometheus ServiceAccount `monitoring/prometheus`):

```bash
kubectl create clusterrolebinding prometheus-stoker-metrics \
  --clusterrole=stoker-stoker-operator-metrics-reader \
  --serviceaccount=monitoring:prometheus
```

If you set `networkPolicy.enabled: true`, only namespaces labelled `metrics: enabled` can reach the metrics port. Label the Prometheus namespace:

```bash
kubectl label namespace monitoring metrics=enabled
```

### PodMonitor (agent)

```yaml
podMonitor:
  enabled: true
```

This creates a `PodMonitor` that selects pods labelled `stoker.io/agent: "true"`. The injection webhook adds this label to every pod it injects. The PodMonitor scrapes the agent's `metrics` port (8083) in all namespaces (`namespaceSelector.any: true`).

Agent metrics are served without authentication. If pod-to-pod traffic in your cluster is not trusted, restrict access to port 8083 with a NetworkPolicy.

### Verify scraping

In the Prometheus UI, open **Status > Targets** and confirm the `stoker` ServiceMonitor and PodMonitor targets are `UP`, or run:

```promql
up{job=~".*stoker.*"}
```

## Alerting rules

```yaml
prometheusRule:
  enabled: true
```

This creates a `PrometheusRule` with six alerts:

| Alert | Fires when | Severity |
|-------|-----------|----------|
| `StokerCRNotReady` | A CR has not been Ready for 10 minutes | warning |
| `StokerRefResolutionSlow` | p95 `ls-remote` duration exceeds 10s for 5 minutes | warning |
| `StokerAgentSyncFailing` | An agent's last sync has failed for 15 minutes | critical |
| `StokerDesignerSessionsBlocking` | Designer sessions have blocked sync for 30 minutes | warning |
| `StokerGatewayDrifted` | Files on a gateway have differed from its last sync for 15 minutes | warning |
| `StokerGitHubAppTokenExpiringSoon` | The cached GitHub App token expires within 60 seconds | warning |

Add your own rules with `prometheusRule.additionalRules`, and selector labels with `prometheusRule.labels`.

## Grafana dashboards

The Helm chart ships two pre-built dashboards under `dashboards/`:

| Dashboard | File | Description |
|-----------|------|-------------|
| **Fleet Overview** | `stoker-fleet.json` | High-level health across all GatewaySync CRs: summary stats, per-CR status cards with drill-down links, CR info table, controller performance, agent averages, webhook rates |
| **GatewaySync Detail** | `stoker-detail.json` | Deep dive into a single CR: conditions, per-gateway status table, controller and agent performance, file breakdown, designer sessions |

The fleet dashboard links to the detail view; click any CR status card to drill down with the namespace and CR pre-populated.

### Auto-provisioning via sidecar

If your Grafana uses the [k8s-sidecar](https://github.com/kiwigrid/k8s-sidecar) (the default in kube-prometheus-stack), enable the dashboard ConfigMap:

```yaml
grafanaDashboard:
  enabled: true
```

The sidecar detects the labeled ConfigMap (`grafana_dashboard: "1"`) and provisions both dashboards automatically.

If the sidecar watches a specific namespace rather than all namespaces, set `grafanaDashboard.namespace` to your Grafana namespace:

```yaml
grafanaDashboard:
  enabled: true
  namespace: monitoring
```

### Manual import

For Grafana instances without the sidecar (standalone, Docker, Grafana Cloud):

1. Pull the chart:

   ```bash
   helm pull oci://ghcr.io/knorrlabs/charts/stoker-operator --untar
   ```

2. In Grafana, open **Dashboards > New > Import** and import `stoker-operator/dashboards/stoker-fleet.json` and `stoker-operator/dashboards/stoker-detail.json`.

Both dashboards use a `$datasource` template variable, so they work with any Prometheus data source.

### Dashboard variables

The **fleet dashboard** has two variables:
- `datasource`: Prometheus data source
- `namespace`: multi-select filter for CR namespaces (defaults to All)

The **detail dashboard** has five variables:
- `datasource`: Prometheus data source
- `namespace`: single CR namespace (from controller metrics)
- `cr`: single GatewaySync CR name
- `agent_namespace`: multi-select filter for agent pod namespaces (from agent metrics)
- `profile`: multi-select filter for sync profiles

:::tip
Controller metrics carry the CR's namespace in `namespace` (preserved by `honorLabels`). Agent metrics carry the gateway pod's namespace from the scrape target. A GatewaySync manages only pods in its own namespace, so the two values match. The detail dashboard still filters them with separate variables because they come from different scrape jobs.
:::

## Useful PromQL queries

**CRs not ready:**
```promql
stoker_controller_cr_ready == 0
```

**Slow reconciles (p95 > 1s):**
```promql
histogram_quantile(0.95, sum by (le, name) (rate(stoker_controller_reconcile_duration_seconds_bucket[5m]))) > 1
```

**Gateways with sync errors:**
```promql
stoker_controller_gateway_sync_status == 2
```

**Agent sync failures in the last hour:**
```promql
increase(stoker_agent_sync_total{result="error"}[1h]) > 0
```

**Rejected webhook requests in the last hour:**
```promql
sum by (status_code) (increase(stoker_webhook_receiver_requests_total{status_code!="202"}[1h])) > 0
```

**Git ref and repo for a CR (info gauge join):**
```promql
stoker_controller_cr_ready * on (name, namespace) group_left(git_repo, git_ref) stoker_controller_cr_info
```
