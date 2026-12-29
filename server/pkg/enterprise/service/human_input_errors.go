package service

import (
	"encoding/json"
	"errors"
	"net/http"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	hi "github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	eeerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

func invalidHumanInputResponse() error {
	return kerrors.New(http.StatusBadGateway, v1.ErrorReason_INTERNAL.String(), "Invalid Dify Human Input response")
}

func humanInputError(err error) error {
	if err == nil {
		return nil
	}
	var upstream *hi.Error
	if !errors.As(err, &upstream) {
		var syntax *json.SyntaxError
		var invalidType *json.UnmarshalTypeError
		if errors.Is(err, hi.ErrInvalidResponse) || errors.As(err, &syntax) || errors.As(err, &invalidType) {
			return invalidHumanInputResponse()
		}
		return unavailableHumanInput()
	}
	// Match the stable code independently of HTTP status. Never infer semantics from a message.
	var reason v1.ErrorReason
	switch upstream.Code {
	case "not_found":
		reason = v1.ErrorReason_HUMAN_INPUT_CHANNEL_NOT_FOUND
	case "conflict":
		reason = v1.ErrorReason_HUMAN_INPUT_CHANNEL_ALREADY_CONFIGURED
	case "im_integration_not_configured":
		reason = v1.ErrorReason_HUMAN_INPUT_CHANNEL_NOT_CONFIGURED
	case "provider_configuration_updated":
		reason = v1.ErrorReason_HUMAN_INPUT_PROVIDER_CONFIGURATION_UPDATED
	case "replacement_required":
		reason = v1.ErrorReason_HUMAN_INPUT_REPLACEMENT_REQUIRED
	case "contact_not_found":
		reason = v1.ErrorReason_HUMAN_INPUT_CONTACT_NOT_FOUND
	case "im_identity_not_found":
		reason = v1.ErrorReason_HUMAN_INPUT_IM_IDENTITY_NOT_FOUND
	case "im_binding_not_found":
		reason = v1.ErrorReason_HUMAN_INPUT_IM_BINDING_NOT_FOUND
	case "im_binding_conflict":
		reason = v1.ErrorReason_HUMAN_INPUT_IM_BINDING_CONFLICT
	case "im_sync_run_not_found":
		reason = v1.ErrorReason_HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND
	case "im_sync_revision_changed":
		reason = v1.ErrorReason_HUMAN_INPUT_IM_SYNC_REVISION_CHANGED
	case "im_sync_dispatch_unavailable":
		reason = v1.ErrorReason_HUMAN_INPUT_IM_SYNC_DISPATCH_UNAVAILABLE
	case "invalid_param", "bad_request":
		return eeerrors.ErrorInvalidArgument
	default:
		return unavailableHumanInput()
	}
	return kerrors.New(upstream.Status, reason.String(), "Dify Human Input operation rejected")
}

func unavailableHumanInput() error {
	return kerrors.New(http.StatusBadGateway, v1.ErrorReason_INTERNAL.String(), "Dify Human Input is unavailable; refresh current state before retrying a command")
}
