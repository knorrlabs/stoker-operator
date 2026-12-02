package webhook

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	stokerv1alpha1 "github.com/knorrlabs/stoker-operator/api/v1alpha1"
	"github.com/knorrlabs/stoker-operator/internal/git"
	stokertypes "github.com/knorrlabs/stoker-operator/pkg/types"
)

const (
	maxPayloadBytes = 1 << 20 // 1 MiB

	// SourceGeneric is the source identifier for generic webhook payloads.
	SourceGeneric = "generic"

	// SourceGitHubPush is the source identifier for GitHub push events.
	SourceGitHubPush = "github-push"

	// githubEventHeader names the GitHub event type of a delivery.
	githubEventHeader = "X-GitHub-Event"
)

// Receiver is an HTTP server that receives webhook payloads and annotates
// GatewaySync CRs with the requested ref. It implements manager.Runnable.
type Receiver struct {
	Client      client.Client
	HMACSecret  string
	BearerToken string
	Port        int32
	Recorder    record.EventRecorder
}

// NeedLeaderElection makes the receiver run on every replica, not just the
// leader. The receiver Service load-balances across all pods; if only the
// leader listened, webhooks routed to followers would be refused.
func (rv *Receiver) NeedLeaderElection() bool {
	return false
}

// Start starts the webhook HTTP server. Blocks until ctx is cancelled.
func (rv *Receiver) Start(ctx context.Context) error {
	log := logf.FromContext(ctx).WithName("webhook-receiver")

	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhook/{namespace}/{crName}", rv.handleWebhook)

	addr := fmt.Sprintf(":%d", rv.Port)
	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(_ net.Listener) context.Context { return ctx },
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	log.Info("starting webhook receiver", "addr", addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("webhook server error: %w", err)
	}
	return nil
}

func (rv *Receiver) handleWebhook(w http.ResponseWriter, r *http.Request) {
	log := logf.FromContext(r.Context()).WithName("webhook-receiver")

	namespace := r.PathValue("namespace")
	crName := r.PathValue("crName")

	// Read body (capped at 1 MiB)
	body, err := io.ReadAll(io.LimitReader(r.Body, maxPayloadBytes))
	if err != nil {
		log.Error(err, "failed to read request body")
		webhookReceiverRequestsTotal.WithLabelValues("unknown", "400").Inc()
		http.Error(w, "failed to read body", http.StatusBadRequest)
		return
	}

	// Validate auth BEFORE any CR lookup — prevents enumeration attacks.
	// If any auth method is configured, at least one must succeed.
	if !rv.authorize(r, body) {
		webhookReceiverRequestsTotal.WithLabelValues("unknown", "401").Inc()
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	// Parse ref from payload (auto-detect format). GitHub push events are
	// detected first: their "ref" is fully qualified and they must only
	// refresh the ref the CR already tracks (#309).
	// Fully qualified refs ("refs/heads/x", "refs/tags/x") are shortened to
	// "x", the form spec.git.ref and the git clients resolve.
	push, isPush := parsePushEvent(r.Header.Get(githubEventHeader), body)
	var ref, source string
	if isPush {
		ref, source = push.Ref, SourceGitHubPush
	} else {
		ref, source = parsePayload(body)
	}
	ref = git.ShortRef(ref)
	if ref == "" {
		webhookReceiverRequestsTotal.WithLabelValues("unknown", "400").Inc()
		http.Error(w, `{"error":"no ref found in payload"}`, http.StatusBadRequest)
		return
	}

	// Look up the GatewaySync CR
	var gs stokerv1alpha1.GatewaySync
	key := types.NamespacedName{Name: crName, Namespace: namespace}
	if err := rv.Client.Get(r.Context(), key, &gs); err != nil {
		log.Error(err, "CR not found", "namespace", namespace, "name", crName)
		webhookReceiverRequestsTotal.WithLabelValues(source, "404").Inc()
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	// A push never changes which ref the CR tracks: pushes to other branches,
	// other tags and deleted refs are acknowledged with 200 and ignored, so
	// GitHub records the delivery as successful.
	if isPush {
		if reason := push.ignoreReason(gs.Spec.Git.Ref); reason != "" {
			log.V(1).Info("webhook ignored", "namespace", namespace, "cr", crName, "ref", push.Ref, "reason", reason)
			webhookReceiverRequestsTotal.WithLabelValues(source, "200").Inc()
			writeJSON(w, http.StatusOK, map[string]any{
				"accepted": false,
				"ref":      push.Ref,
				"reason":   reason,
			})
			return
		}
	}

	// A repeated ref still annotates the CR: requested-at changes, which
	// enqueues a reconcile and makes the controller re-resolve the ref. A
	// branch name stays the same across pushes while its commit moves (#303).
	// It returns 202 like any other request, so callers with
	// successExpression: response.status == 202 keep working.
	if gs.Annotations == nil {
		gs.Annotations = make(map[string]string)
	}
	gs.Annotations[stokertypes.AnnotationRequestedRef] = ref
	gs.Annotations[stokertypes.AnnotationRequestedAt] = time.Now().UTC().Format(time.RFC3339Nano)
	gs.Annotations[stokertypes.AnnotationRequestedBy] = source

	if err := rv.Client.Update(r.Context(), &gs); err != nil {
		log.Error(err, "failed to annotate CR", "namespace", namespace, "name", crName)
		webhookReceiverRequestsTotal.WithLabelValues(source, "500").Inc()
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	rv.Recorder.Eventf(&gs, corev1.EventTypeNormal, "WebhookReceived", "Webhook from %s, ref %q", source, ref)
	log.Info("webhook accepted", "namespace", namespace, "cr", crName, "ref", ref, "source", source)
	webhookReceiverRequestsTotal.WithLabelValues(source, "202").Inc()
	writeJSON(w, http.StatusAccepted, map[string]any{
		"accepted": true,
		"ref":      ref,
	})
}

// authorize returns true if the request passes at least one configured auth
// method. If no auth is configured, all requests are allowed. Supports two
// methods — either can satisfy the check:
//   - HMAC: X-Hub-Signature-256 header validated against HMACSecret
//   - Bearer token: Authorization: Bearer <token> validated against BearerToken
func (rv *Receiver) authorize(r *http.Request, body []byte) bool {
	if rv.HMACSecret == "" && rv.BearerToken == "" {
		return true
	}
	if rv.HMACSecret != "" {
		if ValidateHMAC(body, r.Header.Get("X-Hub-Signature-256"), rv.HMACSecret) == nil {
			return true
		}
	}
	if rv.BearerToken != "" {
		// Compare SHA-256 digests in constant time: hashing first equalizes
		// length so neither content nor token length leaks via timing.
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		want := sha256.Sum256([]byte("Bearer " + rv.BearerToken))
		if subtle.ConstantTimeCompare(got[:], want[:]) == 1 {
			return true
		}
	}
	return false
}

// pushEvent is the part of a GitHub push event payload the receiver uses.
type pushEvent struct {
	// Ref is the fully qualified ref pushed, e.g. "refs/heads/main".
	Ref string `json:"ref"`
	// Deleted is true when the push deleted the ref.
	Deleted bool `json:"deleted"`
}

// parsePushEvent reports whether a delivery is a GitHub push event, either by
// its X-GitHub-Event header or, when the header is missing (e.g. a relay that
// drops headers), by its payload shape: "ref" together with "before", "after"
// and "repository" or "pusher". A plain {"ref": "..."} is not a push.
func parsePushEvent(eventHeader string, body []byte) (pushEvent, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return pushEvent{}, false
	}
	if eventHeader != "push" {
		_, hasRef := raw["ref"]
		_, hasBefore := raw["before"]
		_, hasAfter := raw["after"]
		_, hasRepo := raw["repository"]
		_, hasPusher := raw["pusher"]
		if !hasRef || !hasBefore || !hasAfter || (!hasRepo && !hasPusher) {
			return pushEvent{}, false
		}
	}
	var ev pushEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		// Header says push but the fields have unexpected types: treat it as
		// a push with no ref so the handler rejects it.
		return pushEvent{}, true
	}
	return ev, true
}

// ignoreReason returns why a push should not trigger a sync of a CR that
// tracks trackedRef, or "" when it should. Only a push to the tracked branch
// or tag counts; a push never redirects the CR to another ref.
func (p pushEvent) ignoreReason(trackedRef string) string {
	switch {
	case p.Deleted:
		return "ref deleted"
	case !strings.HasPrefix(p.Ref, "refs/heads/") && !strings.HasPrefix(p.Ref, "refs/tags/"):
		return fmt.Sprintf("unsupported ref %q", p.Ref)
	case git.ShortRef(p.Ref) != git.ShortRef(trackedRef):
		return fmt.Sprintf("push to %q does not match tracked ref %q", p.Ref, trackedRef)
	}
	return ""
}

// parsePayload auto-detects the payload format and extracts the ref.
// Returns (ref, source) where source identifies the detected format.
func parsePayload(body []byte) (string, string) {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", ""
	}

	// 1. GitHub release: { "action": "published", "release": { "tag_name": "2.0.0" } }
	if release, ok := raw["release"].(map[string]any); ok {
		if tag, ok := release["tag_name"].(string); ok && tag != "" {
			return tag, "github"
		}
	}

	// 2. ArgoCD notification: { "app": { "metadata": { "annotations": { "git.ref": "2.0.0" } } } }
	if app, ok := raw["app"].(map[string]any); ok {
		if meta, ok := app["metadata"].(map[string]any); ok {
			if anns, ok := meta["annotations"].(map[string]any); ok {
				if ref, ok := anns["git.ref"].(string); ok && ref != "" {
					return ref, "argocd"
				}
			}
		}
	}

	// 3. Kargo promotion: { "freight": { "commits": [{ "tag": "2.0.0" }] } }
	if freight, ok := raw["freight"].(map[string]any); ok {
		if commits, ok := freight["commits"].([]any); ok && len(commits) > 0 {
			if commit, ok := commits[0].(map[string]any); ok {
				if tag, ok := commit["tag"].(string); ok && tag != "" {
					return tag, "kargo"
				}
			}
		}
	}

	// 4. Generic: { "ref": "2.0.0" }
	if ref, ok := raw["ref"].(string); ok && ref != "" {
		return ref, SourceGeneric
	}

	return "", ""
}

func writeJSON(w http.ResponseWriter, status int, data map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
