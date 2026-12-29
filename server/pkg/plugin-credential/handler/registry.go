package handler

import (
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
)

// HandlerRegistry resolves the correct handler based on credential type.
// It centralizes the type dispatch logic in one place.
type HandlerRegistry struct {
	toolHandler          *ToolHandler
	modelHandler         *ModelHandler
	customerModelHandler *CustomerModelHandler
}

// NewHandlerRegistry creates a new HandlerRegistry with all handlers
func NewHandlerRegistry(
	toolHandler *ToolHandler,
	modelHandler *ModelHandler,
	customerModelHandler *CustomerModelHandler,
) *HandlerRegistry {
	return &HandlerRegistry{
		toolHandler:          toolHandler,
		modelHandler:         modelHandler,
		customerModelHandler: customerModelHandler,
	}
}

// GetHandler returns the appropriate handler for the given credential.
// It resolves the handler based on credential.Type and credential.GeneralModel.
func (r *HandlerRegistry) GetHandler(credential *pc.Credential) (Handler, error) {
	switch credential.Type {
	case v1.CredentialType_CREDENTIAL_TYPE_PLUGIN:
		return r.toolHandler, nil
	case v1.CredentialType_CREDENTIAL_TYPE_MODEL:
		if credential.GeneralModel == v1.GeneralModel_GENERAL_MODEL_CUSTOMER {
			return r.customerModelHandler, nil
		}
		return r.modelHandler, nil
	default:
		return nil, pcerrors.ErrUnsupportedCredentialType
	}
}

// GetToolHandler returns the tool handler directly (for type-specific operations)
func (r *HandlerRegistry) GetToolHandler() *ToolHandler {
	return r.toolHandler
}

// GetModelHandler returns the model handler directly (for type-specific operations)
func (r *HandlerRegistry) GetModelHandler() *ModelHandler {
	return r.modelHandler
}

// GetCustomerModelHandler returns the customer model handler directly (for type-specific operations)
func (r *HandlerRegistry) GetCustomerModelHandler() *CustomerModelHandler {
	return r.customerModelHandler
}
