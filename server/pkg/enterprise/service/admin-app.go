package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-kratos/kratos/v3/errors"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"gopkg.in/yaml.v3"
)

// Operation names follow the proto convention so that Kratos selector
// middleware (AdminApiAuth, LicenseAuth, etc.) can match them by prefix.
const (
	opExportDSL = "/dify.enterprise.api.adminapi.AppService/ExportDSL"
	opImportDSL = "/dify.enterprise.api.adminapi.AppService/ImportDSL"
)

type AdminAppService struct {
	uc *biz.AdminAppUsecase
}

func NewAdminAppService(uc *biz.AdminAppUsecase) *AdminAppService {
	return &AdminAppService{uc: uc}
}

// dslImportResponse is the JSON response for DSL import.
type dslImportResponse struct {
	ID                 string `json:"id"`
	Status             string `json:"status"`
	AppID              string `json:"app_id"`
	AppMode            string `json:"app_mode"`
	CurrentDSLVersion  string `json:"current_dsl_version"`
	ImportedDSLVersion string `json:"imported_dsl_version"`
	Error              string `json:"error,omitempty"`
}

type dslExportPayload struct {
	App struct {
		Name string `yaml:"name"`
	} `yaml:"app"`
}

var invalidFilenameChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)

// HandleExportDSL returns a kratoshttp.HandlerFunc for app DSL download.
func (s *AdminAppService) HandleExportDSL() kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		kratoshttp.SetOperation(ctx, opExportDSL)

		_, err := ctx.Middleware(func(inner context.Context, _ any) (any, error) {
			appID := ctx.Vars().Get("app_id")
			if appID == "" {
				return nil, errors.BadRequest("BAD_REQUEST", "app_id is required")
			}

			includeSecret := strings.EqualFold(ctx.Request().URL.Query().Get("include_secret"), "true")
			result, err := s.uc.ExportDSL(inner, appID, includeSecret)
			if err != nil {
				return nil, err
			}

			filename := buildDSLFilename(appID, result.Data)
			w := ctx.Response()
			w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
			w.WriteHeader(http.StatusOK)
			if _, err := io.WriteString(w, result.Data); err != nil {
				// Header already sent; cannot change the status code.
				return nil, nil
			}
			return nil, nil
		})(ctx, nil)
		return err
	}
}

// HandleImportDSL returns a kratoshttp.HandlerFunc for multipart/form-data DSL import.
// Registered as a custom route because proto doesn't support multipart.
func (s *AdminAppService) HandleImportDSL() kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		kratoshttp.SetOperation(ctx, opImportDSL)

		_, err := ctx.Middleware(func(inner context.Context, _ any) (any, error) {
			workspaceID := ctx.Vars().Get("workspace_id")
			if workspaceID == "" {
				return nil, errors.BadRequest("BAD_REQUEST", "workspace_id is required")
			}

			r := ctx.Request()
			if err := r.ParseMultipartForm(10 << 20); err != nil { // 10 MB max, matches Python DSL_MAX_SIZE
				return nil, errors.BadRequest("BAD_REQUEST", "invalid multipart form: "+err.Error())
			}

			file, _, err := r.FormFile("file")
			if err != nil {
				return nil, errors.BadRequest("BAD_REQUEST", "file field is required")
			}
			defer file.Close()

			yamlBytes, err := io.ReadAll(file)
			if err != nil {
				return nil, errors.BadRequest("BAD_REQUEST", "failed to read file")
			}
			if len(yamlBytes) == 0 {
				return nil, errors.BadRequest("BAD_REQUEST", "file is empty")
			}

			creatorEmail := strings.TrimSpace(r.FormValue("creator_email"))
			if creatorEmail == "" {
				return nil, errors.BadRequest("BAD_REQUEST", "creator_email is required")
			}

			params := &biz.DSLImportParams{
				WorkspaceID:  workspaceID,
				CreatorEmail: creatorEmail,
				YamlContent:  string(yamlBytes),
				Name:         r.FormValue("name"),
				Description:  r.FormValue("description"),
			}

			result, err := s.uc.ImportDSL(inner, params)
			if err != nil {
				return nil, err
			}

			resp := &dslImportResponse{
				ID:                 result.ID,
				Status:             result.Status,
				AppID:              result.AppID,
				AppMode:            result.AppMode,
				CurrentDSLVersion:  result.CurrentDSLVersion,
				ImportedDSLVersion: result.ImportedDSLVersion,
				Error:              result.Error,
			}

			var statusCode int
			switch result.Status {
			case biz.DSLImportStatusFailed:
				statusCode = http.StatusBadRequest
			case biz.DSLImportStatusPending:
				statusCode = http.StatusAccepted
			case biz.DSLImportStatusCompleted, biz.DSLImportStatusCompletedWithWarnings:
				statusCode = http.StatusOK
			default:
				statusCode = http.StatusInternalServerError
			}

			return nil, ctx.JSON(statusCode, resp)
		})(ctx, nil)
		return err
	}
}

func buildDSLFilename(appID, data string) string {
	fallback := appID + ".yml"

	header := data
	if len(header) > 1024 {
		header = header[:1024]
	}

	var payload dslExportPayload
	if err := yaml.Unmarshal([]byte(header), &payload); err != nil {
		return fallback
	}

	if name := sanitizeFilename(strings.TrimSpace(payload.App.Name)); name != "" {
		return name + ".yml"
	}
	return fallback
}

func sanitizeFilename(name string) string {
	if name == "" {
		return ""
	}

	name = invalidFilenameChars.ReplaceAllString(name, "_")
	name = strings.TrimSpace(name)
	name = strings.Trim(name, ".")
	if name == "" {
		return ""
	}
	return name
}
