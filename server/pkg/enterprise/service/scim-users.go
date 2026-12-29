package service

import (
	"log/slog"
	"net/http"

	"github.com/elimity-com/scim"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type UserHandler struct {
	uc     *biz.SCIMUserUsecase
	logger *slog.Logger
}

func (u *UserHandler) Create(r *http.Request, attributes scim.ResourceAttributes) (scim.Resource, error) {
	user, err := u.uc.Create(r.Context(), attributes)

	if err != nil {
		return scim.Resource{}, err
	}

	return user, nil
}

func (u *UserHandler) Get(r *http.Request, id string) (scim.Resource, error) {
	user, err := u.uc.Get(r.Context(), id)

	if err != nil {
		return scim.Resource{}, err
	}

	return user, nil
}

func (u *UserHandler) GetAll(r *http.Request, params scim.ListRequestParams) (scim.Page, error) {
	users, err := u.uc.GetAll(r.Context(), params)

	if err != nil {
		return scim.Page{}, err
	}

	return users, nil
}

func (u *UserHandler) Replace(r *http.Request, id string, attributes scim.ResourceAttributes) (scim.Resource, error) {
	user, err := u.uc.Replace(r.Context(), id, attributes)

	if err != nil {
		return scim.Resource{}, err
	}

	return user, nil
}

func (u *UserHandler) Delete(r *http.Request, id string) error {
	err := u.uc.Delete(r.Context(), id)

	if err != nil {
		return err
	}

	return nil
}

func (u *UserHandler) Patch(r *http.Request, id string, operations []scim.PatchOperation) (scim.Resource, error) {
	user, err := u.uc.Patch(r.Context(), id, operations)

	if err != nil {
		return scim.Resource{}, err
	}

	return user, nil
}

func NewUserHandler(uc *biz.SCIMUserUsecase, logger *slog.Logger) *UserHandler {
	return &UserHandler{
		uc:     uc,
		logger: logger,
	}
}

var _ scim.ResourceHandler = &UserHandler{}
