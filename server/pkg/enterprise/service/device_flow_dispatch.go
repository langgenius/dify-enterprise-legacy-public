package service

import (
	"fmt"
	"log/slog"
	"net/http"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/util/jws"
)

type DeviceFlowDispatcher struct {
	Keyset     *jws.KeySet
	NonceStore biz.StateNonceStore
	licenseUC  *biz.LicenseUsecase
}

func NewDeviceFlowDispatcher(c *conf.Server, nonceStore biz.StateNonceStore, licenseUC *biz.LicenseUsecase) (*DeviceFlowDispatcher, error) {
	ks, err := jws.NewKeySetFromSharedSecret(c.Dify.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("device-flow dispatcher: %w", err)
	}
	return &DeviceFlowDispatcher{Keyset: ks, NonceStore: nonceStore, licenseUC: licenseUC}, nil
}

// DecodeState prefers signed JWS, falling back to legacy base64-JSON; the bool reports whether the state was signature-verified.
func (d *DeviceFlowDispatcher) DecodeState(raw string) (biz.State, bool) {
	if st, err := biz.DecodeSignedState(d.Keyset, raw); err == nil {
		return st, true
	}
	legacy, _ := biz.DecodeBase64State(raw)
	return legacy, false
}

// redirectDeviceFlowError 302s to the trusted callback URL with the generic code, falling back to 500 only if that URL is unusable.
func (d *DeviceFlowDispatcher) redirectDeviceFlowError(w http.ResponseWriter, r *http.Request, state biz.State) {
	target, err := biz.BuildDeviceFlowErrorRedirect(state.IdPCallbackURL, state.UserCode)
	if err != nil {
		slog.Error("device-flow: build error redirect", "err", err)
		http.Error(w, "invalid session", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, target, http.StatusFound)
}

// respondUnsignedState rejects device-flow state that decoded via the legacy unsigned path.
func respondUnsignedState(w http.ResponseWriter) {
	http.Error(w, "device-flow: unsigned state", http.StatusBadRequest)
}

// ErrorResponder returns a closure for pre-dispatch error sites: device-flow generic redirect when verified, 400 when unsigned, else the plain-text fallback.
func (d *DeviceFlowDispatcher) ErrorResponder(
	w http.ResponseWriter, r *http.Request, state biz.State, verified bool,
) func(fallback string) {
	return func(fallback string) {
		if state.Intent != biz.IntentDeviceFlow {
			w.Write([]byte(fallback))
			return
		}
		if !verified {
			respondUnsignedState(w)
			return
		}
		d.redirectDeviceFlowError(w, r, state)
	}
}

// Handle returns true when it wrote the response (302/400) and the caller must stop; false routes back to the normal passport path.
func (d *DeviceFlowDispatcher) Handle(
	w http.ResponseWriter,
	r *http.Request,
	state biz.State,
	verified bool,
	subjectEmail string,
	subjectIssuer string,
) bool {
	if state.Intent != biz.IntentDeviceFlow {
		return false
	}
	if !verified {
		respondUnsignedState(w)
		return true
	}

	if d.licenseUC != nil && !d.licenseUC.IsLicenseAvailable() {
		d.redirectDeviceFlowError(w, r, state)
		return true
	}

	if d.NonceStore != nil {
		ok, err := d.NonceStore.Claim(r.Context(), state.Nonce)
		if err != nil {
			slog.Error("device-flow: nonce store", "err", err)
			d.redirectDeviceFlowError(w, r, state)
			return true
		}
		if !ok {
			d.redirectDeviceFlowError(w, r, state)
			return true
		}
	}

	const assertionTTLSeconds = 300
	assertion, err := biz.SignExternalSubjectAssertion(
		d.Keyset,
		state,
		biz.VerifiedSubject{Email: subjectEmail, Issuer: subjectIssuer},
		assertionTTLSeconds,
	)
	if err != nil {
		slog.Error("device-flow: sign assertion", "err", err)
		d.redirectDeviceFlowError(w, r, state)
		return true
	}

	redirectURL, err := biz.BuildDeviceFlowRedirect(state.IdPCallbackURL, assertion)
	if err != nil {
		slog.Error("device-flow: build redirect", "err", err)
		http.Error(w, "invalid session", http.StatusInternalServerError)
		return true
	}

	http.Redirect(w, r, redirectURL, http.StatusFound)
	return true
}
