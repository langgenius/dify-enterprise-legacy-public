package service

import (
	"log/slog"
	"net/http"

	"github.com/elimity-com/scim"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type GroupHandler struct {
	uc     *biz.SCIMGroupUsecase
	logger *slog.Logger
}

func (g *GroupHandler) Create(r *http.Request, attributes scim.ResourceAttributes) (scim.Resource, error) {
	group, err := g.uc.Create(r.Context(), attributes)
	if err != nil {
		return scim.Resource{}, err
	}
	return group, nil
}

func (g *GroupHandler) Get(r *http.Request, id string) (scim.Resource, error) {
	group, err := g.uc.Get(r.Context(), id)
	if err != nil {
		return scim.Resource{}, err
	}
	return group, nil
}

func (g *GroupHandler) GetAll(r *http.Request, params scim.ListRequestParams) (scim.Page, error) {
	groups, err := g.uc.GetAll(r.Context(), params)
	if err != nil {
		return scim.Page{}, err
	}
	return groups, nil
}

func (g *GroupHandler) Replace(r *http.Request, id string, attributes scim.ResourceAttributes) (scim.Resource, error) {
	group, err := g.uc.Replace(r.Context(), id, attributes)
	if err != nil {
		return scim.Resource{}, err
	}
	return group, nil
}

func (g *GroupHandler) Delete(r *http.Request, id string) error {
	err := g.uc.Delete(r.Context(), id)
	if err != nil {
		return err
	}
	return nil
}

func (g *GroupHandler) Patch(r *http.Request, id string, operations []scim.PatchOperation) (scim.Resource, error) {
	group, err := g.uc.Patch(r.Context(), id, operations)
	if err != nil {
		return scim.Resource{}, err
	}
	return group, nil
}

func NewGroupHandler(uc *biz.SCIMGroupUsecase, logger *slog.Logger) *GroupHandler {
	return &GroupHandler{
		uc:     uc,
		logger: logger,
	}
}

var _ scim.ResourceHandler = &GroupHandler{}
