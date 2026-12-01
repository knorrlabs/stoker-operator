# stoker-operator

![Version: 0.7.0](https://img.shields.io/badge/Version-0.7.0-informational?style=flat-square) ![Type: application](https://img.shields.io/badge/Type-application-informational?style=flat-square) ![AppVersion: 0.7.0](https://img.shields.io/badge/AppVersion-0.7.0-informational?style=flat-square)

Kubernetes operator that syncs Ignition gateway projects from a Git repository

**Homepage:** <https://github.com/knorrlabs/stoker-operator>

## Prerequisites

- Kubernetes 1.36 or later for Stoker v0.8.3 and later (see the
  [compatibility matrix](https://knorrlabs.github.io/stoker-operator/upgrading#kubernetes-version-compatibility)).
  Native sidecars need Kubernetes 1.29 or later.
- Helm 3.8 or later
- [cert-manager](https://cert-manager.io/) (when `certManager.enabled=true`; otherwise set
  `webhook.certSecretName` and `webhook.caBundle`)

## Installation

```bash
helm install stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
  -n stoker-system --create-namespace
```

See the post-install notes (`helm get notes <release>`) for next steps: creating
secrets and applying CRs. Agent RBAC is managed automatically by default.

## Architecture

The operator has two components:

- **Controller**: watches GatewaySync CRs, resolves git refs via `ls-remote`,
  and manages metadata ConfigMaps.
- **Agent sidecar**: injected into gateway pods via MutatingWebhook, clones the
  repo and syncs files to the Ignition data directory.

Two webhook-like features exist and are configured separately:

| Feature | Values key | Description |
|---------|------------|-------------|
| Sidecar injection | `webhook.*` | MutatingWebhook that injects the stoker-agent into annotated pods |
| Push receiver | `webhookReceiver.*` | HTTP endpoint (`POST /webhook/{namespace}/{crName}`) that accepts GitHub release, ArgoCD notification, Kargo promotion, or generic `{"ref": "..."}` payloads for immediate sync. GitHub push events re-sync the tracked branch. |

## Monitoring

Both the controller and agent sidecar expose Prometheus metrics. Enable
`serviceMonitor` and `podMonitor` to have prometheus-operator discover them
automatically.

### Grafana Dashboards

Two pre-built dashboards are included in `dashboards/`:

| Dashboard | File | Purpose |
|-----------|------|---------|
| **Fleet Overview** | `stoker-fleet.json` | High-level health across all GatewaySync CRs: summary stats, CR status cards, controller performance, agent averages, webhooks |
| **GatewaySync Detail** | `stoker-detail.json` | Deep dive into a single CR: conditions, per-gateway status table, controller and agent performance, file breakdown, designer sessions |

The fleet dashboard links to the detail view. Click any CR card to drill down.

**Sidecar auto-discovery (kube-prometheus-stack).** If your Grafana uses the
[k8s-sidecar](https://github.com/kiwigrid/k8s-sidecar) (the default in
kube-prometheus-stack), enable the dashboard ConfigMap:

```yaml
grafanaDashboard:
  enabled: true
```

The sidecar detects the labeled ConfigMap and provisions both dashboards
automatically. This is additive: it does not modify or remove any existing
dashboards. If the sidecar watches a specific namespace rather than all
namespaces, set `grafanaDashboard.namespace` to your Grafana namespace.

**Manual import.** For Grafana instances without the sidecar (standalone,
Docker, Grafana Cloud), copy the JSON files and import them via
**Dashboards > New > Import** in the Grafana UI. Both dashboards use a
`$datasource` template variable so they work with any Prometheus data source.

## Requirements

Kubernetes: `>= 1.28.0`

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| affinity | object | `{"podAntiAffinity":{"preferredDuringSchedulingIgnoredDuringExecution":[{"podAffinityTerm":{"labelSelector":{"matchLabels":{"app.kubernetes.io/name":"stoker-operator"}},"topologyKey":"kubernetes.io/hostname"},"weight":100}]}}` | Pod affinity rules. Defaults to soft anti-affinity so the two replicas prefer separate nodes but still schedule on a single-node cluster such as kind. Use `requiredDuringSchedulingIgnoredDuringExecution` on a multi-node cluster where you want the spread guaranteed. |
| agentImage | object | `{"repository":"ghcr.io/knorrlabs/stoker-agent","tag":""}` | Agent sidecar image injected into gateway pods by the webhook. |
| agentImage.repository | string | `"ghcr.io/knorrlabs/stoker-agent"` | Image repository for the sync agent sidecar. |
| agentImage.tag | string | `""` | Image tag. Defaults to the chart's appVersion if empty. A GatewaySync's `spec.agent.image` overrides both agent image values. |
| certManager | object | `{"enabled":true}` | cert-manager integration for webhook TLS certificates. Requires cert-manager to be installed in the cluster. |
| certManager.enabled | bool | `true` | Create a self-signed Issuer and Certificate for webhook TLS. Requires cert-manager to be installed in the cluster. When false and `webhook.enabled` is true, set `webhook.certSecretName` and `webhook.caBundle`, or the render fails. |
| controller | object | `{"logDevMode":"false"}` | Controller configuration. |
| controller.logDevMode | string | `"false"` | Enable zap Development mode for the controller logger. Development mode disables V-level filtering and uses console-friendly output. Set to "true" only for local development. |
| crds | object | `{"enabled":true,"keep":true}` | GatewaySync CRD management. |
| crds.enabled | bool | `true` | Render the GatewaySync CRD as a chart resource so `helm upgrade` keeps it current. Set false if you manage the CRD out of band (GitOps, cluster admin, separate release). |
| crds.keep | bool | `true` | Annotate the CRD with `helm.sh/resource-policy: keep` so `helm uninstall` does not delete it. Deleting the CRD cascade-deletes every GatewaySync CR in the cluster. |
| fullnameOverride | string | `""` | Override the full release name used in resource names. |
| grafanaDashboard | object | `{"annotations":{},"enabled":false,"labels":{},"namespace":""}` | Grafana dashboard provisioning via sidecar auto-discovery. Creates a ConfigMap labeled `grafana_dashboard: "1"` that the Grafana sidecar (k8s-sidecar) detects and provisions automatically. This is the standard pattern used by kube-prometheus-stack and does not affect existing dashboards. If your Grafana instance does not use the sidecar, you can import the dashboard JSON manually from charts/stoker-operator/dashboards/stoker-fleet.json and charts/stoker-operator/dashboards/stoker-detail.json. |
| grafanaDashboard.annotations | object | `{}` | Annotations for the dashboard ConfigMap. |
| grafanaDashboard.enabled | bool | `false` | Create a ConfigMap containing the two Stoker Grafana dashboards (fleet and detail). Enable when your Grafana uses the k8s-sidecar for dashboard auto-discovery (default in kube-prometheus-stack). |
| grafanaDashboard.labels | object | `{}` | Additional labels for the dashboard ConfigMap. The `grafana_dashboard: "1"` label is always set; add another label here if your sidecar selects on it. |
| grafanaDashboard.namespace | string | `""` | Namespace for the dashboard ConfigMap. Defaults to the release namespace. Set this to your Grafana namespace if the sidecar only watches a specific namespace. |
| image | object | `{"pullPolicy":"IfNotPresent","repository":"ghcr.io/knorrlabs/stoker-operator","tag":""}` | Controller container image configuration. |
| image.pullPolicy | string | `"IfNotPresent"` | Image pull policy (Always, IfNotPresent, Never). |
| image.repository | string | `"ghcr.io/knorrlabs/stoker-operator"` | Image repository for the controller manager. |
| image.tag | string | `""` | Image tag. Defaults to the chart's appVersion if empty. |
| imagePullSecrets | list | `[]` | Credentials for private container registries. Example:   imagePullSecrets:     - name: my-registry-secret |
| leaderElection | object | `{"enabled":true}` | Leader election prevents multiple controller instances from reconciling simultaneously. Disable only for single-replica development setups, and set `replicaCount: 1` when you do. |
| leaderElection.enabled | bool | `true` | Enable leader election for controller manager. |
| metrics | object | `{"enabled":true,"service":{"port":8443,"type":"ClusterIP"}}` | Metrics endpoint configuration. The controller exposes Prometheus metrics over HTTPS on the metrics service port. |
| metrics.enabled | bool | `true` | Enable the metrics Service. |
| metrics.service.port | int | `8443` | Port the metrics service listens on. |
| metrics.service.type | string | `"ClusterIP"` | Service type for the metrics endpoint. |
| nameOverride | string | `""` | Override the chart name used in resource names. |
| networkPolicy | object | `{"enabled":false}` | NetworkPolicy for the controller pods. Allows the metrics port from namespaces labeled `metrics: enabled`, the webhook port (`webhook.port`) from any source because API server source IPs vary by distribution, and the receiver port (`webhookReceiver.port`) from any source when the receiver is enabled. All other ingress is denied. |
| networkPolicy.enabled | bool | `false` | Create a NetworkPolicy for the controller. Leave false (see above). |
| nodeSelector | object | `{}` | Node selector labels for scheduling the controller pod. Example:   nodeSelector:     kubernetes.io/os: linux |
| podAnnotations | object | `{}` | Additional annotations to add to the controller pod. |
| podDisruptionBudget | object | `{"enabled":true,"maxUnavailable":1,"minAvailable":null}` | PodDisruptionBudget for the controller. Only meaningful with `replicaCount` >= 2. With a single replica, `minAvailable: 1` blocks voluntary node drains and `maxUnavailable: 1` protects nothing. |
| podDisruptionBudget.enabled | bool | `true` | Create the PodDisruptionBudget. Keeps a voluntary node drain from taking every controller replica at once, which would empty the webhook Service. |
| podDisruptionBudget.maxUnavailable | int | `1` | Maximum unavailable replicas. Takes precedence over `minAvailable`; set to null to use `minAvailable`. |
| podDisruptionBudget.minAvailable | int | `nil` | Minimum available replicas. Used only when `maxUnavailable` is null. |
| podLabels | object | `{}` | Additional labels to add to the controller pod. |
| podMonitor | object | `{"enabled":false,"interval":"","labels":{},"scrapeTimeout":""}` | PodMonitor for scraping agent sidecar metrics across all namespaces. Requires the prometheus-operator CRDs to be installed in the cluster. |
| podMonitor.enabled | bool | `false` | Create a PodMonitor resource for agent sidecars. |
| podMonitor.interval | string | `""` | Scrape interval. Falls back to the Prometheus default if empty. |
| podMonitor.labels | object | `{}` | Additional labels for the PodMonitor (e.g. for Prometheus selector matching). |
| podMonitor.scrapeTimeout | string | `""` | Scrape timeout. Falls back to the Prometheus default if empty. |
| priorityClassName | string | `""` | PriorityClass for the controller pod, e.g. system-cluster-critical. Protects the operator from eviction under node pressure. |
| prometheusRule | object | `{"additionalRules":[],"enabled":false,"labels":{}}` | PrometheusRule for Stoker alerting rules. Requires the prometheus-operator CRDs to be installed in the cluster. |
| prometheusRule.additionalRules | list | `[]` | Additional alerting rules appended to the default set. |
| prometheusRule.enabled | bool | `false` | Create a PrometheusRule resource with default alerts. |
| prometheusRule.labels | object | `{}` | Additional labels for the PrometheusRule. |
| rbac | object | `{"autoBindAgent":{"enabled":true}}` | RBAC configuration for the agent sidecar. |
| rbac.autoBindAgent.enabled | bool | `true` | Automatically create RoleBindings for the agent sidecar in namespaces where GatewaySync CRs exist. The controller discovers ServiceAccounts from gateway pods and binds only those SAs to the stoker-agent ClusterRole. Disable for environments that manage RBAC externally (e.g., GitOps-managed RBAC). |
| replicaCount | int | `2` | Number of controller replicas. Only one replica holds the leader lock at a time; additional replicas provide fast failover. Two is the default so the webhook Service keeps an endpoint while a node drains or the controller is rescheduled. Dropping to 1 reintroduces the window where gateway pods are admitted with no agent sidecar. |
| resources | object | `{"limits":{"cpu":"500m","memory":"128Mi"},"requests":{"cpu":"10m","memory":"64Mi"}}` | CPU and memory resource requests/limits for the controller container. The controller runs git ls-remote (no clone) and watches CRs, so resource requirements are modest. |
| serviceMonitor | object | `{"enabled":false,"interval":"","labels":{},"scrapeTimeout":""}` | Prometheus ServiceMonitor for automatic scrape target discovery. Requires the prometheus-operator CRDs to be installed in the cluster. |
| serviceMonitor.enabled | bool | `false` | Create a ServiceMonitor resource. |
| serviceMonitor.interval | string | `""` | Scrape interval. Falls back to the Prometheus default if empty. |
| serviceMonitor.labels | object | `{}` | Additional labels for the ServiceMonitor (e.g. for Prometheus selector matching). |
| serviceMonitor.scrapeTimeout | string | `""` | Scrape timeout. Falls back to the Prometheus default if empty. |
| tolerations | list | `[]` | Tolerations for scheduling the controller pod on tainted nodes. |
| webhook | object | `{"caBundle":"","certSecretName":"","enabled":true,"failurePolicy":"Ignore","namespaceSelector":{"requireLabel":false},"objectSelector":{},"port":9443}` | Mutating webhook for sidecar injection. When enabled, pods with annotation `stoker.io/inject: "true"` get the stoker-agent sidecar injected automatically. By default, injection works in all namespaces except kube-system and kube-node-lease. |
| webhook.caBundle | string | `""` | Base64-encoded PEM CA bundle that signed the certificate in `certSecretName`, set as the webhook `caBundle`. Required when `certManager.enabled` is false. |
| webhook.certSecretName | string | `""` | Name of an existing `kubernetes.io/tls` Secret (keys `tls.crt` and `tls.key`) in the release namespace that holds the webhook serving certificate. Required when `certManager.enabled` is false. The certificate must be valid for `<fullname>-webhook-service.<namespace>.svc`. |
| webhook.enabled | bool | `true` | Enable the MutatingWebhookConfiguration and webhook Service. |
| webhook.failurePolicy | string | `"Ignore"` | How the API server reacts when the webhook is unreachable. `Ignore` (default) fails open: pod creation succeeds without the agent sidecar, so a gateway can start silently unsynced. `Fail` fails closed and is the safer production choice, but a webhook outage then blocks pod creation for everything the selectors match. Only set `Fail` together with `replicaCount` >= 2, a PodDisruptionBudget, and an `objectSelector` narrow enough that unrelated workloads are never gated on this webhook. |
| webhook.namespaceSelector.requireLabel | bool | `false` | Require the stoker.io/injection=enabled label on namespaces for sidecar injection. When false (default), the webhook intercepts pod creates in all namespaces except kube-system and kube-node-lease. Enable for regulated environments that require explicit namespace opt-in. |
| webhook.objectSelector | object | `{}` | Label selector limiting which pods the webhook is consulted for. Empty (default) means every pod in the selected namespaces. Note this matches pod LABELS: the `stoker.io/inject` opt-in is an annotation, so it cannot be used here. Give injected gateways a dedicated label and select on it to make `failurePolicy: Fail` safe. Example:   objectSelector:     matchLabels:       stoker.io/managed: "true" |
| webhook.port | int | `9443` | Port the webhook server listens on in the controller container. Passed to the controller as `--webhook-port` and used as the Service targetPort. |
| webhookReceiver | object | `{"enabled":false,"hmac":{"secret":"","secretRef":{"key":"webhook-secret","name":""}},"ingress":{"annotations":{},"enabled":false,"hosts":[],"ingressClassName":"","tls":[]},"port":9444,"token":{"secret":"","secretRef":{"key":"webhook-token","name":""}}}` | Webhook receiver for event-driven sync. Accepts GitHub release, ArgoCD, Kargo, or generic {"ref": "..."} payloads, and GitHub push events for the branch the GatewaySync tracks. Disabled by default. When disabled, the controller does not start the HTTP receiver server. When enabled with neither hmac nor token configured, any network client that can reach the Service can trigger a reconcile. Configure hmac or token for production use. |
| webhookReceiver.enabled | bool | `false` | Enable the webhook receiver HTTP server and its Service. |
| webhookReceiver.hmac | object | `{"secret":"","secretRef":{"key":"webhook-secret","name":""}}` | HMAC secret for validating webhook signatures (X-Hub-Signature-256). Provide either a literal value or a reference to an existing Secret. |
| webhookReceiver.hmac.secret | string | `""` | HMAC secret value. Ignored if secretRef is set. |
| webhookReceiver.hmac.secretRef | object | `{"key":"webhook-secret","name":""}` | Reference to an existing Secret containing the HMAC key. |
| webhookReceiver.hmac.secretRef.key | string | `"webhook-secret"` | Key within the Secret. |
| webhookReceiver.hmac.secretRef.name | string | `""` | Name of the Secret. |
| webhookReceiver.ingress | object | `{"annotations":{},"enabled":false,"hosts":[],"ingressClassName":"","tls":[]}` | Ingress for the webhook receiver. Exposes the receiver outside the cluster for push-event-driven syncs from Kargo, GitHub, or other external systems. |
| webhookReceiver.ingress.annotations | object | `{}` | Annotations for the Ingress resource. Use to configure your ingress controller or attach a cert-manager certificate. Example (AWS ALB internal):   kubernetes.io/ingress.class: alb   alb.ingress.kubernetes.io/scheme: internal   alb.ingress.kubernetes.io/group.name: my-group   alb.ingress.kubernetes.io/target-type: ip Example (nginx + cert-manager):   cert-manager.io/cluster-issuer: letsencrypt-prod   nginx.ingress.kubernetes.io/ssl-redirect: "true" |
| webhookReceiver.ingress.enabled | bool | `false` | Create an Ingress resource for the webhook receiver. Has no effect unless webhookReceiver.enabled is also true. |
| webhookReceiver.ingress.hosts | list | `[]` | Hosts and paths to expose. At least one host is required when enabled. Example:   - host: stoker.example.com     paths:       - path: /webhook         pathType: Prefix |
| webhookReceiver.ingress.ingressClassName | string | `""` | Ingress class name (e.g. "nginx", "traefik", "alb"). When empty, the cluster default ingress class is used. |
| webhookReceiver.ingress.tls | list | `[]` | TLS configuration. Omit to rely on ingress controller defaults or cert-manager annotations. Example:   - secretName: stoker-webhook-tls     hosts:       - stoker.example.com |
| webhookReceiver.port | int | `9444` | Port for the inbound webhook receiver. |
| webhookReceiver.token | object | `{"secret":"","secretRef":{"key":"webhook-token","name":""}}` | Static bearer token for authenticating webhook requests. Kargo and other callers that cannot compute HMAC signatures should use this. If both token and hmac are configured, either method can authorize a request. |
| webhookReceiver.token.secret | string | `""` | Bearer token value. Ignored if secretRef is set. |
| webhookReceiver.token.secretRef | object | `{"key":"webhook-token","name":""}` | Reference to an existing Secret containing the bearer token. |
| webhookReceiver.token.secretRef.key | string | `"webhook-token"` | Key within the Secret. |
| webhookReceiver.token.secretRef.name | string | `""` | Name of the Secret. |

