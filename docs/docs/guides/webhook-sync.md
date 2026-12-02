---
sidebar_position: 3
title: Webhook Sync
description: Trigger instant syncs from releases, CI, ArgoCD, or Kargo via webhook.
---

# Webhook Sync

By default, Stoker polls for git changes at a configurable interval (default 60s). For faster feedback, configure a webhook so a release, a CI job, or a promotion triggers a sync immediately.

## Prerequisites

- Stoker installed with the Helm chart.
- A GatewaySync that already resolves its ref (`RefResolved=True`).
- For senders outside the cluster: an ingress controller with TLS.

## Enable the webhook receiver

The Helm chart disables the webhook receiver by default.

1. Create a Secret holding the HMAC key:

   ```bash
   kubectl create secret generic webhook-hmac -n stoker-system \
     --from-literal=webhook-secret="$(openssl rand -hex 32)"
   ```

2. Enable the receiver in your Helm values and reference the Secret:

   ```yaml
   webhookReceiver:
     enabled: true
     hmac:
       secretRef:
         name: webhook-hmac
         key: webhook-secret
   ```

   Or with `--set`:

   ```bash
   helm upgrade stoker oci://ghcr.io/knorrlabs/charts/stoker-operator \
     -n stoker-system --reuse-values \
     --set webhookReceiver.enabled=true \
     --set webhookReceiver.hmac.secretRef.name=webhook-hmac
   ```

   Without `--reuse-values`, `helm upgrade --set` resets every other value to the chart default.

## How it works

The controller runs an HTTP server (port 9444) that accepts webhook payloads. When a payload arrives:

1. The receiver validates auth: when HMAC or a bearer token is configured, the request must pass at least one of them.
2. The receiver extracts the ref from the payload (it auto-detects the format) and shortens a fully qualified ref, such as `refs/heads/main` or `refs/tags/v2.0.0`, to its name (`main`, `v2.0.0`).
3. The receiver annotates the GatewaySync CR with the requested ref.
4. The annotation change triggers a reconcile. The controller resolves the ref and writes the commit to `stoker-metadata-{crName}`, and each agent applies it within a few seconds.

## Endpoint

```
POST /webhook/{namespace}/{crName}
```

- `{namespace}`: the namespace of the GatewaySync CR
- `{crName}`: the name of the GatewaySync CR

When `webhookReceiver.enabled` is true, the Helm chart creates a Service for the webhook receiver named `<release>-stoker-operator-webhook-receiver`.

## Responses

| Status | Meaning |
|--------|---------|
| `202` | Accepted: the CR was annotated. Returned for every accepted request, including one that repeats the current ref. The body is `{"accepted":true,"ref":"<ref>"}`. |
| `400` | The body is unreadable, is not JSON, or contains no ref |
| `401` | HMAC or a bearer token is configured and the request passed neither |
| `404` | No GatewaySync with that name exists in that namespace |
| `500` | The CR could not be updated (for example, an update conflict). Retry the request. |

On success, the receiver sets three annotations on the CR and records a `WebhookReceived` event:

- `stoker.io/requested-ref`: the ref from the payload. It overrides `spec.git.ref` until `spec.git.ref` matches it (a leading `v` is ignored on both sides); the controller then removes it.
- `stoker.io/requested-at`: when the request arrived. Since the release after v0.8.4, the receiver refreshes it on every request (RFC 3339 with nanoseconds), so a webhook that repeats a branch name makes the controller run `ls-remote` again and pick up a moved branch immediately. In v0.8.4 and earlier, a repeated ref returned `202` without touching the CR.
- `stoker.io/requested-by`: the detected format: `github`, `argocd`, `kargo`, or `generic`.

## Exposing the receiver

The webhook receiver Service must be reachable from your git hosting provider or CI/CD system. Common approaches:

**Ingress via Helm values (recommended):**

```yaml
webhookReceiver:
  enabled: true
  ingress:
    enabled: true
    annotations:
      cert-manager.io/cluster-issuer: letsencrypt-prod
      nginx.ingress.kubernetes.io/ssl-redirect: "true"
    hosts:
      - host: stoker.example.com
        paths:
          - path: /webhook
            pathType: Prefix
    tls:
      - secretName: stoker-webhook-tls
        hosts:
          - stoker.example.com
```

**Port-forward (for testing):**

```bash
kubectl port-forward -n stoker-system svc/stoker-stoker-operator-webhook-receiver 9444:9444
```

This Service name assumes the release name `stoker`.

:::warning NetworkPolicy blocks the receiver
If you set `networkPolicy.enabled: true`, the chart's NetworkPolicy admits only metrics traffic to the controller pods, so webhook requests on port 9444 are dropped. Add your own NetworkPolicy that lets your ingress controller reach port 9444 on the controller pods. See [issue #310](https://github.com/knorrlabs/stoker-operator/issues/310).
:::

## Payload formats

The receiver auto-detects the payload format. No configuration is needed. It reads payloads up to 1 MiB; a larger body is truncated, so its HMAC check fails.

### GitHub release

```json
{
  "action": "published",
  "release": {
    "tag_name": "v2.0.0"
  }
}
```

The receiver accepts every release event, whatever its `action` (`created`, `edited`, `deleted`, `prereleased`, and so on). A draft release whose tag does not exist yet fails ref resolution.

### GitHub push

Detected by the `X-GitHub-Event: push` header, or by a payload with `ref`, `before`, `after` and `repository` or `pusher`:

```json
{
  "ref": "refs/heads/main",
  "before": "6113728f27ae82c7b1a177c8d03f9e96e0adf246",
  "after": "59b20b8d5c6ff8d09518454d4dd8b7a30f095ab5",
  "repository": { "full_name": "example/ignition-config" }
}
```

A push only re-resolves the ref the GatewaySync already tracks. It never switches the CR to another branch or tag. The receiver acts on a push only when its branch or tag matches `spec.git.ref`, and answers `200` with `{"accepted": false, "reason": "..."}` without touching the CR when:

- the push is to a branch or tag other than `spec.git.ref`
- the push deleted the branch or tag (`"deleted": true`)

To move a CR to a new tag, use **Releases** or a generic payload.

### ArgoCD notification

```json
{
  "app": {
    "metadata": {
      "annotations": {
        "git.ref": "v2.0.0"
      }
    }
  }
}
```

### Kargo promotion

```json
{
  "freight": {
    "commits": [
      {
        "tag": "v2.0.0"
      }
    ]
  }
}
```

### Generic

Any system can trigger a sync by sending:

```json
{
  "ref": "v2.0.0"
}
```

`ref` must be a tag name, a branch name, or a full 40-character commit SHA. A `refs/heads/` or `refs/tags/` prefix is removed. Short SHAs are not resolved.

Unlike a push, a generic payload switches the CR to the ref it names.

## Authentication

Configure at least one auth method for production. If both are set, either method can authorize a request.

Keep both values in Secrets referenced with `secretRef`. An inline `secret` value is written in plain text into the controller Deployment, where anyone who can read the Deployment can see it.

### HMAC (GitHub-compatible)

HMAC validates the `X-Hub-Signature-256` header, the standard used by GitHub webhooks: `sha256=` followed by the hex HMAC-SHA256 of the raw request body. Use it when your sender can compute signatures (GitHub, custom senders).

```yaml
webhookReceiver:
  hmac:
    secretRef:
      name: webhook-hmac
      key: webhook-secret
    # secret: "..."                    # inline alternative, not recommended
```

### Bearer token

Any HTTP client that can set headers can authenticate with a static bearer token. The receiver validates the `Authorization: Bearer <token>` header; no signature computation is required.

```yaml
webhookReceiver:
  token:
    secretRef:
      name: webhook-token-secret
      key: webhook-token
    # secret: "..."                    # inline alternative, not recommended
```

The sender must include the header:

```
Authorization: Bearer <token>
```

:::warning
If neither HMAC nor a bearer token is configured, anyone who can reach the endpoint can point any GatewaySync at any branch, tag, or commit in its repository. Configure one, keep it in a Secret, and expose the receiver only over TLS: a bearer token sent over plain HTTP can be captured and replayed. Both secrets are global to the controller, so whoever holds one can target every CR.
:::

## GitHub webhook setup

1. Go to your repository **Settings → Webhooks → Add webhook**.
2. Set **Payload URL** to `https://stoker.example.com/webhook/{namespace}/{crName}`.
3. Set **Content type** to `application/json`.
4. Set **Secret** to the HMAC key stored in your `webhook-hmac` Secret.
5. Choose **Let me select individual events** and select **Releases** (to deploy each new tag) or **Pushes** (to re-sync the branch in `spec.git.ref` whenever it changes; pushes to other branches are ignored).
6. Click **Add webhook**.

GitHub sends a `ping` event when you add the webhook. It has no ref, so the receiver returns `400`. That failed delivery is expected.

A webhook stored by Stoker v0.8.4 or earlier may hold a fully qualified ref such as `refs/heads/main`. The controller now resolves it by its short name, so no manual cleanup is needed.

### Test the webhook

With HMAC, sign the exact bytes you send:

```bash
BODY='{"ref":"v1.0.0"}'
SIG=$(printf '%s' "$BODY" | openssl dgst -sha256 -hmac "$WEBHOOK_SECRET" | awk '{print $NF}')
curl -sS -X POST https://stoker.example.com/webhook/my-namespace/my-sync \
  -H "Content-Type: application/json" \
  -H "X-Hub-Signature-256: sha256=$SIG" \
  --data-raw "$BODY"
```

With a bearer token, replace the signature header with `-H "Authorization: Bearer $WEBHOOK_TOKEN"`.

A successful request returns `202 Accepted` with:

```json
{"accepted":true,"ref":"v1.0.0"}
```

Confirm that the CR picked it up:

```bash
kubectl get gs my-sync -n my-namespace -o jsonpath='{.metadata.annotations.stoker\.io/requested-ref}'
```

## Combining with polling

Webhooks and polling are complementary. A good production pattern:

- Set a **long poll interval** (for example, `5m`) as a fallback in case a webhook is missed
- Use **webhooks** for instant sync on releases and promotions

```yaml
spec:
  polling:
    enabled: true
    interval: "5m"  # Fallback only: webhooks handle normal flow
```

To disable polling entirely when relying solely on webhooks:

```yaml
spec:
  polling:
    enabled: false
```

## Next steps

- [Helm Values](../reference/helm-values.md#push-receiver-webhook): webhook receiver configuration
- [Annotations Reference](../reference/annotations.md): CR annotations set by the receiver
