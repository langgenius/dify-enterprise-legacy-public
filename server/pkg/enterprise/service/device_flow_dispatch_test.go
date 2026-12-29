package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

func newTestDispatcher(t *testing.T) *DeviceFlowDispatcher {
	t.Helper()
	c := &conf.Server{Dify: &conf.Server_Dify{SecretKey: "test-shared-secret"}}
	d, err := NewDeviceFlowDispatcher(c, biz.NewMemoryStateNonceStore(), nil)
	if err != nil {
		t.Fatalf("NewDeviceFlowDispatcher: %v", err)
	}
	return d
}

func deviceFlowState() biz.State {
	return biz.State{
		Intent:         biz.IntentDeviceFlow,
		UserCode:       "ABCD-1234",
		Nonce:          "nonce-a",
		IdPCallbackURL: "https://api.example.com/openapi/v1/oauth/device/sso-complete",
	}
}

func TestDispatcher_Handle_ReturnsFalseForNonDeviceFlow(t *testing.T) {
	d := newTestDispatcher(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	if d.Handle(w, r, biz.State{Intent: ""}, true, "u@x", "") {
		t.Fatal("non-device-flow intent must not be handled")
	}
}

func TestDispatcher_Handle_UnsignedDeviceFlowRejectedWithoutRedirect(t *testing.T) {
	d := newTestDispatcher(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	if !d.Handle(w, r, deviceFlowState(), false, "e@x", "https://idp") {
		t.Fatal("device_flow intent must be handled")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unsigned device flow must be 400, got %d", w.Code)
	}
	if w.Header().Get("Location") != "" {
		t.Fatalf("unsigned device flow must not redirect, got Location=%q", w.Header().Get("Location"))
	}
}

func TestDispatcher_Handle_DeviceFlowRedirectsToAssertion(t *testing.T) {
	d := newTestDispatcher(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	if !d.Handle(w, r, deviceFlowState(), true, "ext@partner.com", "https://idp.partner.com") {
		t.Fatal("device_flow intent must be handled")
	}
	if w.Code != http.StatusFound || !strings.Contains(w.Header().Get("Location"), "sso_assertion=") {
		t.Fatalf("expected 302 with sso_assertion, got %d loc=%q", w.Code, w.Header().Get("Location"))
	}
}

func TestDispatcher_Handle_NonceReplayRedirectsGeneric(t *testing.T) {
	d := newTestDispatcher(t)
	state := deviceFlowState()

	w1 := httptest.NewRecorder()
	if !d.Handle(w1, httptest.NewRequest(http.MethodPost, "/", nil), state, true, "e@x", "https://idp.partner.com") || w1.Code != http.StatusFound {
		t.Fatalf("first call should 302, got %d", w1.Code)
	}
	w2 := httptest.NewRecorder()
	if !d.Handle(w2, httptest.NewRequest(http.MethodPost, "/", nil), state, true, "e@x", "https://idp.partner.com") {
		t.Fatal("replay must still be handled")
	}
	if w2.Code != http.StatusFound || !strings.Contains(w2.Header().Get("Location"), "sso_error=sso_failed") {
		t.Fatalf("replay must redirect generic, got %d loc=%q", w2.Code, w2.Header().Get("Location"))
	}
}

func TestDispatcher_Handle_SignFailureRedirectsGeneric(t *testing.T) {
	d := newTestDispatcher(t)
	w := httptest.NewRecorder()
	// Empty issuer makes SignExternalSubjectAssertion fail.
	if !d.Handle(w, httptest.NewRequest(http.MethodPost, "/", nil), deviceFlowState(), true, "e@x", "") {
		t.Fatal("device_flow intent must be handled")
	}
	loc := w.Header().Get("Location")
	if w.Code != http.StatusFound || !strings.Contains(loc, "sso_error=sso_failed") {
		t.Fatalf("sign failure must redirect generic, got %d loc=%q", w.Code, loc)
	}
	if strings.Contains(loc, "issuer") {
		t.Fatalf("redirect must not leak internal detail: %q", loc)
	}
}

func TestDispatcher_ErrorResponder_NonDeviceFlowWritesFallback(t *testing.T) {
	d := newTestDispatcher(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	respond := d.ErrorResponder(w, r, biz.State{Intent: ""}, true)
	respond("error config error")
	if w.Code != http.StatusOK || w.Body.String() != "error config error" {
		t.Fatalf("non-device-flow must write fallback: code=%d body=%q", w.Code, w.Body.String())
	}
}

func TestDispatcher_ErrorResponder_VerifiedDeviceFlowRedirects(t *testing.T) {
	d := newTestDispatcher(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	respond := d.ErrorResponder(w, r, deviceFlowState(), true)
	respond("error config error")
	loc := w.Header().Get("Location")
	if w.Code != http.StatusFound || !strings.Contains(loc, "sso_error=sso_failed") || !strings.Contains(loc, "user_code=ABCD-1234") {
		t.Fatalf("device-flow error must redirect generic, got %d loc=%q", w.Code, loc)
	}
	if strings.Contains(w.Body.String(), "config error") {
		t.Fatalf("must not write fallback text for device flow: %q", w.Body.String())
	}
}

func TestDispatcher_ErrorResponder_UnsignedDeviceFlow400(t *testing.T) {
	d := newTestDispatcher(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	respond := d.ErrorResponder(w, r, deviceFlowState(), false)
	respond("error config error")
	if w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
		t.Fatalf("unsigned must be 400 no redirect: code=%d loc=%q", w.Code, w.Header().Get("Location"))
	}
}

func TestDispatcher_DecodeState_ReportsVerified(t *testing.T) {
	d := newTestDispatcher(t)
	s := biz.State{Intent: biz.IntentDeviceFlow, UserCode: "X"}

	signed, err := s.EncodeSigned(d.Keyset, 300)
	if err != nil {
		t.Fatalf("EncodeSigned: %v", err)
	}
	got, verified := d.DecodeState(signed)
	if !verified || got.UserCode != "X" || got.Intent != biz.IntentDeviceFlow {
		t.Fatalf("signed: verified=%v state=%+v", verified, got)
	}

	legacy, _ := s.Encoded()
	got2, verified2 := d.DecodeState(legacy)
	if verified2 {
		t.Fatal("legacy base64 must report verified=false")
	}
	if got2.UserCode != "X" {
		t.Fatalf("legacy lost fields: %+v", got2)
	}
}
