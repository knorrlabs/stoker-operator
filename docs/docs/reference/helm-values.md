---
sidebar_position: 2
slug: /reference/helm-values
title: Helm Values
description: All configurable values for the Stoker operator Helm chart.
---

# Helm Values Reference

This page lists the values of the Stoker operator Helm chart, grouped by topic. Install the operator with Helm, then override any value below with `--set` or a values file:

```bash
helm install stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
  -n stoker-system --create-namespace
```

The [chart README](https://github.com/knorrlabs/stoker-operator/blob/main/charts/stoker-operator/README.md), generated from `values.yaml`, is the authoritative list of values.

## All Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `replicaCount` | int | `2` | Number of controller replicas. One replica holds the leader lock and reconciles; the others are warm standbys. Every replica serves the injection webhook, so two replicas keep the webhook Service available during a node drain. With `1`, gateway pods created while the controller is down are admitted without the agent sidecar. |
| `image.repository` | string | `ghcr.io/knorrlabs/stoker-operator` | Image repository for the controller manager. |
| `image.tag` | string | `""` | Image tag. Defaults to the chart's appVersion if empty. |
| `image.pullPolicy` | string | `IfNotPresent` | Image pull policy. |
| `imagePullSecrets` | list | `[]` | Credentials for private container registries. |
| `nameOverride` | string | `""` | Override the chart name used in resource names. |
| `fullnameOverride` | string | `""` | Override the full release name. |
| `agentImage.repository` | string | `ghcr.io/knorrlabs/stoker-agent` | Image repository for the sync agent sidecar. |
| `agentImage.tag` | string | `""` | Agent image tag. Defaults to the chart's appVersion if empty. A GatewaySync's `spec.agent.image` overrides both agent image values for that CR's gateways. |
| `leaderElection.enabled` | bool | `true` | Enable leader election. If you disable it, also set `replicaCount: 1`; with the default of two replicas, both controllers reconcile at once. |
| `resources.requests.cpu` | string | `10m` | Controller CPU request. |
| `resources.requests.memory` | string | `64Mi` | Controller memory request. |
| `resources.limits.cpu` | string | `500m` | Controller CPU limit. |
| `resources.limits.memory` | string | `128Mi` | Controller memory limit. |
| `nodeSelector` | object | `{}` | Node selector labels for the controller pod. |
| `tolerations` | list | `[]` | Tolerations for scheduling on tainted nodes. |
| `podAnnotations` | object | `{}` | Additional annotations to add to the controller pod. |
| `podLabels` | object | `{}` | Additional labels to add to the controller pod. |
| `affinity` | object | soft pod anti-affinity on `kubernetes.io/hostname` | Affinity rules for the controller pod. The default prefers to place replicas on separate nodes but still schedules them on a single-node cluster. Use `requiredDuringSchedulingIgnoredDuringExecution` to guarantee the spread, or `{}` to remove the rule. |
| `priorityClassName` | string | `""` | PriorityClass for the controller pod (for example `system-cluster-critical`). Protects the operator from eviction under node pressure. |
| `controller.logDevMode` | string | `"false"` | Enable zap Development mode for the controller logger. Development mode disables V-level filtering and uses console-friendly output. Set to `"true"` only for local development. |

### Controller availability

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `podDisruptionBudget.enabled` | bool | `true` | Create a PodDisruptionBudget for the controller, so a voluntary node drain cannot evict every replica at once. Only meaningful with `replicaCount` of 2 or more. |
| `podDisruptionBudget.maxUnavailable` | int | `1` | Maximum unavailable replicas. Takes precedence over `minAvailable`; set it to `null` to use `minAvailable`. |
| `podDisruptionBudget.minAvailable` | int | `null` | Minimum available replicas. Used only when `maxUnavailable` is `null`. |

### CRDs

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `crds.enabled` | bool | `true` | Render the `GatewaySync` CRD as a chart resource so `helm upgrade` keeps it current. Set `false` to manage the CRD out of band (GitOps, cluster admin, separate release). |
| `crds.keep` | bool | `true` | Annotate the CRD with `helm.sh/resource-policy: keep` so `helm uninstall` does not delete it. Deleting the CRD cascade-deletes every `GatewaySync` in the cluster. |

### cert-manager

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `certManager.enabled` | bool | `true` | Create a self-signed Issuer and Certificate for webhook TLS. Requires cert-manager. When false, set `webhook.certSecretName` and `webhook.caBundle` (see [Bring your own webhook certificate](../installation.md#bring-your-own-webhook-certificate)). |

### Metrics & Monitoring

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `metrics.enabled` | bool | `true` | Serve controller metrics over HTTPS (authenticated) and create the metrics Service. When `false`, the controller does not serve metrics. |
| `metrics.service.type` | string | `ClusterIP` | Service type for the metrics endpoint. |
| `metrics.service.port` | int | `8443` | Port the metrics service listens on. |
| `serviceMonitor.enabled` | bool | `false` | Create a Prometheus ServiceMonitor for the controller. Requires prometheus-operator CRDs. |
| `serviceMonitor.labels` | object | `{}` | Additional labels for the ServiceMonitor (for example, for Prometheus selector matching). |
| `serviceMonitor.interval` | string | `""` | Scrape interval. Falls back to the Prometheus default if empty. |
| `serviceMonitor.scrapeTimeout` | string | `""` | Scrape timeout. Falls back to the Prometheus default if empty. |
| `podMonitor.enabled` | bool | `false` | Create a PodMonitor for agent sidecar metrics. Requires prometheus-operator CRDs. |
| `podMonitor.labels` | object | `{}` | Additional labels for the PodMonitor. |
| `podMonitor.interval` | string | `""` | Scrape interval for agent metrics. |
| `podMonitor.scrapeTimeout` | string | `""` | Scrape timeout for agent metrics. |
| `prometheusRule.enabled` | bool | `false` | Create a PrometheusRule resource with default alerting rules. Requires prometheus-operator CRDs. |
| `prometheusRule.labels` | object | `{}` | Additional labels for the PrometheusRule (for example, for Prometheus selector matching). |
| `prometheusRule.additionalRules` | list | `[]` | Extra alerting rules appended to the default set. |
| `grafanaDashboard.enabled` | bool | `false` | Create a ConfigMap containing the two Grafana dashboards (fleet overview and CR detail). Enable when your Grafana uses the k8s-sidecar for auto-discovery. |
| `grafanaDashboard.namespace` | string | `""` | Namespace for the dashboard ConfigMap. Defaults to the release namespace. Set it to your Grafana namespace if the sidecar only watches a specific namespace. |
| `grafanaDashboard.labels` | object | `{}` | Additional labels for the dashboard ConfigMap. The `grafana_dashboard: "1"` label is always set. |
| `grafanaDashboard.annotations` | object | `{}` | Annotations for the dashboard ConfigMap. |
| `networkPolicy.enabled` | bool | `false` | Create a NetworkPolicy for the controller. Allows the metrics port from namespaces labeled `metrics: enabled`, the webhook port from any source (API server source IPs vary by distribution), and the receiver port from any source when `webhookReceiver.enabled=true`. All other ingress is denied. |

See the [Monitoring guide](../guides/monitoring.md) for details on available metrics and dashboard setup.

### Sidecar Injection Webhook

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `webhook.enabled` | bool | `true` | Create the MutatingWebhookConfiguration and webhook Service. |
| `webhook.port` | int | `9443` | Port the webhook server listens on. Passed to the controller as `--webhook-port` and used as the Service `targetPort`. |
| `webhook.certSecretName` | string | `""` | Existing `kubernetes.io/tls` Secret (`tls.crt`, `tls.key`) in the release namespace with the webhook serving certificate. Required when `certManager.enabled=false`. |
| `webhook.caBundle` | string | `""` | Base64-encoded PEM CA that signed `webhook.certSecretName`, set as the webhook `caBundle`. Required when `certManager.enabled=false`. |
| `webhook.failurePolicy` | string | `Ignore` | What the API server does when the webhook is unreachable. `Ignore` admits the pod without the agent sidecar. `Fail` blocks pod creation; use it only with `replicaCount` of 2 or more, a PodDisruptionBudget, and a narrow `webhook.objectSelector`. |
| `webhook.objectSelector` | object | `{}` | Label selector that limits which pods the webhook is called for. It matches pod labels, not the `stoker.io/inject` annotation, so give your gateways a dedicated label to select on. |
| `webhook.namespaceSelector.requireLabel` | bool | `false` | Require the `stoker.io/injection=enabled` label on namespaces for injection. When `false`, injection works in all namespaces except `kube-system` and `kube-node-lease`. |

The webhook injects the agent sidecar into pods with annotation `stoker.io/inject: "true"`. By default, injection works in all namespaces except `kube-system` and `kube-node-lease`. Set `webhook.namespaceSelector.requireLabel=true` to require the `stoker.io/injection=enabled` namespace label.

With `webhook.enabled=true` and `certManager.enabled=false`, the render fails unless both `webhook.certSecretName` and `webhook.caBundle` are set.

### Agent RBAC

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `rbac.autoBindAgent.enabled` | bool | `true` | Automatically create RoleBindings for the agent sidecar in namespaces where GatewaySync CRs exist. The controller discovers ServiceAccounts from gateway pods and binds them to the `stoker-agent` ClusterRole. Disable for environments that manage RBAC externally. |

### Push Receiver (Webhook)

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `webhookReceiver.enabled` | bool | `false` | Enable the webhook receiver HTTP server and its Service. When disabled, the controller does not start the receiver. |
| `webhookReceiver.port` | int | `9444` | Port for the inbound webhook receiver (when enabled). |
| `webhookReceiver.hmac.secret` | string | `""` | HMAC secret value for `X-Hub-Signature-256` validation. Ignored if `secretRef` is set. |
| `webhookReceiver.hmac.secretRef.name` | string | `""` | Name of an existing Secret containing the HMAC key. |
| `webhookReceiver.hmac.secretRef.key` | string | `webhook-secret` | Key within the HMAC Secret. |
| `webhookReceiver.token.secret` | string | `""` | Static bearer token for `Authorization: Bearer` validation. Ignored if `secretRef` is set. |
| `webhookReceiver.token.secretRef.name` | string | `""` | Name of an existing Secret containing the bearer token. |
| `webhookReceiver.token.secretRef.key` | string | `webhook-token` | Key within the token Secret. |
| `webhookReceiver.ingress.enabled` | bool | `false` | Create an Ingress for the webhook receiver. Has no effect unless `webhookReceiver.enabled` is also `true`. |
| `webhookReceiver.ingress.ingressClassName` | string | `""` | Ingress class name (for example `nginx`, `traefik`, `alb`). Uses the cluster default when empty. |
| `webhookReceiver.ingress.annotations` | object | `{}` | Annotations for the Ingress resource (ingress controller config, cert-manager, and so on). |
| `webhookReceiver.ingress.hosts` | list | `[]` | List of `{host, paths[]}` entries. Each path requires `path` and `pathType`. |
| `webhookReceiver.ingress.tls` | list | `[]` | TLS configuration: list of `{secretName, hosts[]}` entries. |

The push receiver accepts `POST /webhook/{namespace}/{crName}` and auto-detects the payload format from GitHub releases, ArgoCD notifications, Kargo promotions, or generic `{"ref": "..."}` bodies. GitHub push events re-sync the branch the GatewaySync tracks; pushes to other branches are ignored. If both HMAC and bearer token are configured, either method can authorize a request.

:::warning
When enabled without any auth, any client that can reach the endpoint can trigger a reconcile. Configure `hmac` (GitHub-style) or `token` (bearer token, for Kargo and other CI/CD systems) for production use.
:::
