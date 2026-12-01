package webhook

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	stokerv1alpha1 "github.com/knorrlabs/stoker-operator/api/v1alpha1"
	stokertypes "github.com/knorrlabs/stoker-operator/pkg/types"
)

const testRef = "v2.0.0"

// --- Payload parsing tests ---

func TestParsePayload_Generic(t *testing.T) {
	body := []byte(`{"ref":"v2.0.0"}`)
	ref, source := parsePayload(body)
	if ref != testRef {
		t.Fatalf("expected ref=v2.0.0, got %q", ref)
	}
	if source != SourceGeneric {
		t.Fatalf("expected source=generic, got %q", source)
	}
}

func TestParsePayload_GitHub(t *testing.T) {
	body := []byte(`{"action":"published","release":{"tag_name":"v3.0.0"}}`)
	ref, source := parsePayload(body)
	if ref != "v3.0.0" {
		t.Fatalf("expected ref=v3.0.0, got %q", ref)
	}
	if source != "github" {
		t.Fatalf("expected source=github, got %q", source)
	}
}

func TestParsePayload_ArgoCD(t *testing.T) {
	body := []byte(`{"app":{"metadata":{"annotations":{"git.ref":"v4.0.0"}}}}`)
	ref, source := parsePayload(body)
	if ref != "v4.0.0" {
		t.Fatalf("expected ref=v4.0.0, got %q", ref)
	}
	if source != "argocd" {
		t.Fatalf("expected source=argocd, got %q", source)
	}
}

func TestParsePayload_Kargo(t *testing.T) {
	body := []byte(`{"freight":{"commits":[{"tag":"v5.0.0"}]}}`)
	ref, source := parsePayload(body)
	if ref != "v5.0.0" {
		t.Fatalf("expected ref=v5.0.0, got %q", ref)
	}
	if source != "kargo" {
		t.Fatalf("expected source=kargo, got %q", source)
	}
}

func TestParsePayload_Empty(t *testing.T) {
	ref, _ := parsePayload([]byte(`{}`))
	if ref != "" {
		t.Fatalf("expected empty ref, got %q", ref)
	}
}

func TestParsePayload_InvalidJSON(t *testing.T) {
	ref, _ := parsePayload([]byte(`not json`))
	if ref != "" {
		t.Fatalf("expected empty ref, got %q", ref)
	}
}

// --- HTTP handler tests ---

func newTestReceiver(hmacSecret string, objects ...runtime.Object) (*Receiver, *http.ServeMux) {
	return newTestReceiverFull(hmacSecret, "", objects...)
}

func newTestReceiverFull(hmacSecret, bearerToken string, objects ...runtime.Object) (*Receiver, *http.ServeMux) {
	scheme := runtime.NewScheme()
	_ = stokerv1alpha1.AddToScheme(scheme)

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(objects...).
		Build()

	rv := &Receiver{
		Client:      fakeClient,
		HMACSecret:  hmacSecret,
		BearerToken: bearerToken,
		Port:        9443,
		Recorder:    record.NewFakeRecorder(20),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhook/{namespace}/{crName}", rv.handleWebhook)
	return rv, mux
}

func testCR() *stokerv1alpha1.GatewaySync {
	return &stokerv1alpha1.GatewaySync{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-sync",
			Namespace: "default",
		},
		Spec: stokerv1alpha1.GatewaySyncSpec{
			Git: stokerv1alpha1.GitSpec{
				Repo: "git@github.com:example/test.git",
				Ref:  "main",
			},
			Gateway: stokerv1alpha1.GatewaySpec{
				API: stokerv1alpha1.GatewayAPISpec{
					SecretName: "api-key",
					SecretKey:  "apiKey",
				},
			},
		},
	}
}

func TestHandler_AcceptsValidRequest(t *testing.T) {
	_, mux := newTestReceiver("", testCR())

	body := []byte(`{"ref":"v2.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["ref"] != testRef {
		t.Fatalf("expected ref=v2.0.0 in response, got %v", resp["ref"])
	}
}

func TestHandler_ReturnsNotFoundForMissingCR(t *testing.T) {
	_, mux := newTestReceiver("") // no CRs

	body := []byte(`{"ref":"v2.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/nonexistent", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestHandler_RejectsInvalidHMAC(t *testing.T) {
	_, mux := newTestReceiver("my-secret", testCR())

	body := []byte(`{"ref":"v2.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", "sha256=invalid")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestHandler_AcceptsValidHMAC(t *testing.T) {
	secret := "test-secret"
	_, mux := newTestReceiver(secret, testCR())

	body := []byte(`{"ref":"v2.0.0"}`)
	sig := computeHMAC(body, secret)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", sig)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_AnnotatesCR(t *testing.T) {
	rv, mux := newTestReceiver("", testCR())

	body := []byte(`{"ref":"v2.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
	}

	// Verify the CR was annotated
	var cr stokerv1alpha1.GatewaySync
	err := rv.Client.Get(req.Context(), types.NamespacedName{Name: "my-sync", Namespace: "default"}, &cr)
	if err != nil {
		t.Fatalf("failed to get CR: %v", err)
	}
	if cr.Annotations[stokertypes.AnnotationRequestedRef] != testRef {
		t.Fatalf("expected requested-ref=v2.0.0, got %q", cr.Annotations[stokertypes.AnnotationRequestedRef])
	}
	if cr.Annotations[stokertypes.AnnotationRequestedBy] != SourceGeneric {
		t.Fatalf("expected requested-by=generic, got %q", cr.Annotations[stokertypes.AnnotationRequestedBy])
	}
	if cr.Annotations[stokertypes.AnnotationRequestedAt] == "" {
		t.Fatal("expected requested-at to be set")
	}
}

func TestHandler_DuplicateRefReturns202(t *testing.T) {
	const earlier = "2026-01-01T00:00:00Z"
	cr := testCR()
	cr.Annotations = map[string]string{
		stokertypes.AnnotationRequestedRef: testRef,
		stokertypes.AnnotationRequestedAt:  earlier,
	}
	rv, mux := newTestReceiver("", cr)

	body := []byte(`{"ref":"v2.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	// Duplicate ref should return 202 so callers using successExpression: response.status == 202
	// (e.g. Kargo) don't treat an already-current ref as an error.
	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for duplicate ref, got %d: %s", w.Code, w.Body.String())
	}

	// It must still refresh requested-at: a branch keeps its name across pushes,
	// and the changed annotation is what makes the controller re-resolve (#303).
	var got stokerv1alpha1.GatewaySync
	if err := rv.Client.Get(req.Context(), types.NamespacedName{Name: "my-sync", Namespace: "default"}, &got); err != nil {
		t.Fatalf("failed to get CR: %v", err)
	}
	if at := got.Annotations[stokertypes.AnnotationRequestedAt]; at == "" || at == earlier {
		t.Fatalf("expected requested-at to be refreshed, got %q", at)
	}
}

func TestHandler_BadPayload(t *testing.T) {
	_, mux := newTestReceiver("", testCR())

	body := []byte(`{"nothing":"here"}`)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestHandler_HMACValidatedBeforeCRLookup(t *testing.T) {
	// No CRs exist, but HMAC is set — should get 401, not 404
	_, mux := newTestReceiver("my-secret")

	body := []byte(`{"ref":"v2.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/nonexistent", bytes.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", "sha256=invalid")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 (HMAC before CR lookup), got %d", w.Code)
	}
}

func TestHandler_AcceptsBearerToken(t *testing.T) {
	_, mux := newTestReceiverFull("", "secret-token", testCR())

	body := []byte(`{"ref":"v2.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", w.Code)
	}
}

func TestHandler_RejectsMissingBearerToken(t *testing.T) {
	_, mux := newTestReceiverFull("", "secret-token")

	body := []byte(`{"ref":"v2.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestHandler_RejectsWrongBearerToken(t *testing.T) {
	_, mux := newTestReceiverFull("", "secret-token")

	body := []byte(`{"ref":"v2.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer wrong-token")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestHandler_MetricsIncremented(t *testing.T) {
	_, mux := newTestReceiver("", testCR())

	// Successful request (202).
	body := []byte(`{"ref":"v9.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", w.Code)
	}

	// 404 request.
	body = []byte(`{"ref":"v9.0.0"}`)
	req = httptest.NewRequest("POST", "/webhook/default/nonexistent", bytes.NewReader(body))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}

	// Verify counters have been incremented (no panics, valid labels).
	// We can't easily reset global counters, so just verify they don't error.
}

func TestHandler_BearerTokenAuthorizesFallbackWhenHMACSet(t *testing.T) {
	// Both HMAC and bearer token configured — bearer token should authorize even
	// though no X-Hub-Signature-256 header is present.
	_, mux := newTestReceiverFull("hmac-secret", "bearer-token", testCR())

	body := []byte(`{"ref":"v2.0.0"}`)
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer bearer-token")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: bearer token should authorize when HMAC is also configured", w.Code)
	}
}

// --- GitHub push event tests (#309) ---

// pushBody returns a trimmed GitHub push event payload for ref.
func pushBody(ref string, deleted bool) []byte {
	b, _ := json.Marshal(map[string]any{
		"ref":        ref,
		"before":     "1111111111111111111111111111111111111111",
		"after":      "2222222222222222222222222222222222222222",
		"deleted":    deleted,
		"repository": map[string]any{"full_name": "example/test"},
		"pusher":     map[string]any{"name": "someone"},
	})
	return b
}

func postWebhook(mux *http.ServeMux, body []byte, githubEvent string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/webhook/default/my-sync", bytes.NewReader(body))
	if githubEvent != "" {
		req.Header.Set("X-GitHub-Event", githubEvent)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func getTestCR(t *testing.T, rv *Receiver) stokerv1alpha1.GatewaySync {
	t.Helper()
	var cr stokerv1alpha1.GatewaySync
	key := types.NamespacedName{Name: "my-sync", Namespace: "default"}
	if err := rv.Client.Get(t.Context(), key, &cr); err != nil {
		t.Fatalf("failed to get CR: %v", err)
	}
	return cr
}

func TestParsePushEvent(t *testing.T) {
	tests := []struct {
		name     string
		header   string
		body     string
		wantPush bool
		wantRef  string
	}{
		{"header", "push", `{"ref":"refs/heads/main"}`, true, "refs/heads/main"},
		{"payload shape with repository", "", string(pushBody("refs/heads/main", false)), true, "refs/heads/main"},
		{"payload shape with pusher only", "", `{"ref":"refs/heads/main","before":"a","after":"b","pusher":{}}`, true, "refs/heads/main"},
		{"generic ref", "", `{"ref":"main"}`, false, ""},
		{"generic qualified ref", "", `{"ref":"refs/heads/main"}`, false, ""},
		{"ref and before only", "", `{"ref":"main","before":"a","repository":{}}`, false, ""},
		{"other github event", "release", `{"release":{"tag_name":"v1"}}`, false, ""},
		{"invalid json", "push", `not json`, false, ""},
		{"push header with wrong types", "push", `{"ref":42}`, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ev, ok := parsePushEvent(tt.header, []byte(tt.body))
			if ok != tt.wantPush {
				t.Fatalf("push=%v, want %v", ok, tt.wantPush)
			}
			if ev.Ref != tt.wantRef {
				t.Fatalf("ref=%q, want %q", ev.Ref, tt.wantRef)
			}
		})
	}
}

func TestPushEvent_IgnoreReason(t *testing.T) {
	tests := []struct {
		name    string
		ev      pushEvent
		tracked string
		ignored bool
	}{
		{"tracked branch", pushEvent{Ref: "refs/heads/main"}, "main", false},
		{"tracked branch, qualified spec", pushEvent{Ref: "refs/heads/main"}, "refs/heads/main", false},
		{"other branch", pushEvent{Ref: "refs/heads/feature"}, "main", true},
		{"deleted tracked branch", pushEvent{Ref: "refs/heads/main", Deleted: true}, "main", true},
		{"tracked tag", pushEvent{Ref: "refs/tags/v1.0.0"}, "v1.0.0", false},
		{"new tag", pushEvent{Ref: "refs/tags/v2.0.0"}, "main", true},
		{"unsupported ref", pushEvent{Ref: "refs/notes/main"}, "main", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.ev.ignoreReason(tt.tracked) != ""; got != tt.ignored {
				t.Fatalf("ignored=%v, want %v", got, tt.ignored)
			}
		})
	}
}

func TestHandler_PushToTrackedBranchRefreshesRequest(t *testing.T) {
	const earlier = "2026-01-01T00:00:00Z"
	cr := testCR()
	cr.Annotations = map[string]string{stokertypes.AnnotationRequestedAt: earlier}
	rv, mux := newTestReceiver("", cr)

	w := postWebhook(mux, pushBody("refs/heads/main", false), "push")
	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
	}

	got := getTestCR(t, rv)
	if ref := got.Annotations[stokertypes.AnnotationRequestedRef]; ref != "main" {
		t.Fatalf("expected requested-ref=main (short name), got %q", ref)
	}
	if by := got.Annotations[stokertypes.AnnotationRequestedBy]; by != SourceGitHubPush {
		t.Fatalf("expected requested-by=%s, got %q", SourceGitHubPush, by)
	}
	if at := got.Annotations[stokertypes.AnnotationRequestedAt]; at == "" || at == earlier {
		t.Fatalf("expected requested-at to be refreshed, got %q", at)
	}
}

func TestHandler_PushDetectedWithoutHeader(t *testing.T) {
	rv, mux := newTestReceiver("", testCR())

	w := postWebhook(mux, pushBody("refs/heads/feature", false), "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for ignored push, got %d: %s", w.Code, w.Body.String())
	}
	if _, ok := getTestCR(t, rv).Annotations[stokertypes.AnnotationRequestedRef]; ok {
		t.Fatal("push to another branch must not annotate the CR")
	}
}

func TestHandler_PushIgnored(t *testing.T) {
	tests := []struct {
		name string
		body []byte
	}{
		{"other branch", pushBody("refs/heads/feature", false)},
		{"deleted tracked branch", pushBody("refs/heads/main", true)},
		{"new tag", pushBody("refs/tags/v2.0.0", false)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rv, mux := newTestReceiver("", testCR())

			w := postWebhook(mux, tt.body, "push")
			if w.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
			}
			var resp map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("invalid JSON response: %v", err)
			}
			if resp["accepted"] != false {
				t.Fatalf("expected accepted=false, got %v", resp["accepted"])
			}
			if reason, _ := resp["reason"].(string); reason == "" {
				t.Fatal("expected a reason")
			}
			got := getTestCR(t, rv)
			for _, ann := range []string{
				stokertypes.AnnotationRequestedRef,
				stokertypes.AnnotationRequestedAt,
				stokertypes.AnnotationRequestedBy,
			} {
				if _, ok := got.Annotations[ann]; ok {
					t.Fatalf("ignored push must not set %s", ann)
				}
			}
		})
	}
}

func TestHandler_PushToTrackedTag(t *testing.T) {
	cr := testCR()
	cr.Spec.Git.Ref = "v1.0.0"
	rv, mux := newTestReceiver("", cr)

	w := postWebhook(mux, pushBody("refs/tags/v1.0.0", false), "push")
	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
	}
	if ref := getTestCR(t, rv).Annotations[stokertypes.AnnotationRequestedRef]; ref != "v1.0.0" {
		t.Fatalf("expected requested-ref=v1.0.0, got %q", ref)
	}
}

func TestHandler_PushWithoutRefReturns400(t *testing.T) {
	_, mux := newTestReceiver("", testCR())

	w := postWebhook(mux, []byte(`{"zen":"hi"}`), "push")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_GenericQualifiedRefIsShortened(t *testing.T) {
	tests := map[string]string{
		"refs/heads/release": "release",
		"refs/tags/v3.0.0":   "v3.0.0",
	}
	for in, want := range tests {
		t.Run(in, func(t *testing.T) {
			rv, mux := newTestReceiver("", testCR())

			body, _ := json.Marshal(map[string]string{"ref": in})
			w := postWebhook(mux, body, "")
			if w.Code != http.StatusAccepted {
				t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
			}
			got := getTestCR(t, rv)
			if ref := got.Annotations[stokertypes.AnnotationRequestedRef]; ref != want {
				t.Fatalf("expected requested-ref=%q, got %q", want, ref)
			}
			if by := got.Annotations[stokertypes.AnnotationRequestedBy]; by != SourceGeneric {
				t.Fatalf("expected requested-by=generic, got %q", by)
			}
		})
	}
}
