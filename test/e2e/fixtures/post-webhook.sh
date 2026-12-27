#!/bin/sh
# POSTs a payload to the webhook receiver from inside the cluster, for the
# GatewaySync test-wr in $NAMESPACE, and checks the HTTP status.
#
#   post-webhook.sh <expected status> <json payload>
#
# The status is read from the pod's log after curl exits. `kubectl run --rm -i`
# loses the output when curl finishes before kubectl attaches.
set -eu

expected="$1"
payload="$2"
pod=curl-webhook

controller_ip=$(kubectl get pod -n stoker-system -l app.kubernetes.io/name=stoker-operator \
  -o jsonpath='{.items[0].status.podIP}')

# IfNotPresent uses the image setup.sh loaded. The default for :latest is to
# contact the registry for every pod.
kubectl run "$pod" -n "$NAMESPACE" --restart=Never \
  --image=curlimages/curl:latest --image-pull-policy=IfNotPresent -- \
  curl -sS --max-time 10 -o /dev/null -w 'HTTP status: %{http_code}\n' -X POST \
  -H "Content-Type: application/json" -d "$payload" \
  "http://${controller_ip}:9444/webhook/${NAMESPACE}/test-wr"

phase=""
for _ in $(seq 1 40); do
  phase=$(kubectl get pod "$pod" -n "$NAMESPACE" -o jsonpath='{.status.phase}')
  case "$phase" in Succeeded | Failed) break ;; esac
  sleep 1
done

output=$(kubectl logs "$pod" -n "$NAMESPACE" 2>&1 || true)
kubectl delete pod "$pod" -n "$NAMESPACE" --wait=true >/dev/null

echo "$output"
if ! echo "$output" | grep -qx "HTTP status: $expected"; then
  echo "expected HTTP status $expected (curl pod phase: $phase)"
  exit 1
fi
