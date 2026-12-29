package data

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	difyutils "github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

const (
	fileGrantErrorFileNotFound   = "file_not_found"
	fileGrantErrorAppNotFound    = "app_not_found"
	fileGrantErrorInvalidSubject = "invalid_subject"
	fileGrantErrorInvalidRequest = "invalid_request"
)

type difyFileGrants struct {
	grants apiv1.FileGrants
}

func NewDifyFileGrants(dify difyclient.DifyInterface) *difyFileGrants {
	return &difyFileGrants{grants: dify.APIV1().FileGrants()}
}

func (g *difyFileGrants) MintFileGrant(
	ctx context.Context,
	req biz.MintFileGrantCmd,
) (*biz.FileGrant, error) {
	scopes := make([]gen.FileGrantScope, len(req.Scopes))
	for i, scope := range req.Scopes {
		scopes[i] = gen.FileGrantScope(scope)
	}
	payload := gen.FileGrantMintPayload{
		TenantId:        req.TenantID.String(),
		AppId:           req.AppID.String(),
		Subject:         req.Subject,
		IsAnonymous:     &req.IsAnonymous,
		Scopes:          scopes,
		TtlSeconds:      int(req.TTL / time.Second),
		FileIds:         fileGrantRefs(req.Files),
		OptionalFileIds: fileGrantRefs(req.OptionalFiles),
	}
	if !req.RunDeadline.IsZero() {
		payload.RunDeadline = new(int(req.RunDeadline.Unix()))
	}
	minted, err := g.grants.Mint(ctx, payload)
	if err != nil {
		return nil, mapFileGrantError(err)
	}
	granted, err := grantedRunFiles(minted.Files)
	if err != nil {
		return nil, err
	}
	optional, err := grantedOptionalRunFiles(minted.OptionalFiles)
	if err != nil {
		return nil, err
	}
	return &biz.FileGrant{
		Grant:     minted.Grant,
		ExpiresAt: time.Unix(int64(minted.ExpiresAt), 0).UTC(),
		Limits: biz.RunFileLimits{
			FileSizeLimit:           int64(minted.Limits.FileSizeLimit),
			ImageFileSizeLimit:      int64(minted.Limits.ImageFileSizeLimit),
			AudioFileSizeLimit:      int64(minted.Limits.AudioFileSizeLimit),
			VideoFileSizeLimit:      int64(minted.Limits.VideoFileSizeLimit),
			WorkflowFileUploadLimit: int64(minted.Limits.WorkflowFileUploadLimit),
			BatchCountLimit:         int64(minted.Limits.BatchCountLimit),
		},
		Files:         granted,
		OptionalFiles: optional,
	}, nil
}

func (g *difyFileGrants) ResolveChatMessageFileURL(
	ctx context.Context,
	req biz.ChatMessageFileResolveQuery,
) (string, error) {
	grant, err := g.MintFileGrant(ctx, biz.MintFileGrantCmd{
		TenantID:    req.TenantID,
		AppID:       req.AppID,
		Subject:     req.Subject,
		IsAnonymous: req.IsAnonymous,
		Scopes:      []string{"resolve"},
		TTL:         req.TTL,
		Files:       []biz.RunFileRef{req.File},
	})
	if err != nil {
		return "", err
	}
	resolved, err := g.grants.Resolve(ctx, grant.Grant, apiv1.ResolveFilesRequest{
		Files: ptr.Deref(fileGrantRefs([]biz.RunFileRef{req.File})),
	})
	if err != nil {
		return "", mapFileGrantError(err)
	}
	if resolved == nil || len(resolved.Files) != 1 ||
		resolved.Files[0].Id != req.File.ID.String() || ptr.Deref(resolved.Files[0].Kind) != gen.FileKind(req.File.Kind) {
		return "", fmt.Errorf("%w: dify returned an unexpected resolved file", biz.ErrFileGrantUnavailable)
	}
	if !resolved.Files[0].Ok {
		return "", biz.ErrRunFileNotFound
	}
	location, err := url.Parse(ptr.Deref(resolved.Files[0].Url))
	if err != nil || location.Host == "" || (location.Scheme != "http" && location.Scheme != "https") {
		return "", fmt.Errorf("%w: dify returned an invalid file URL", biz.ErrFileGrantUnavailable)
	}
	return location.String(), nil
}

func (g *difyFileGrants) OpenServiceAPIFile(
	ctx context.Context,
	req biz.ServiceAPIFileQuery,
) (*biz.ServiceAPIFile, error) {
	file := biz.RunFileRef{ID: req.FileID, Kind: req.Kind}
	grant, err := g.MintFileGrant(ctx, biz.MintFileGrantCmd{
		TenantID: req.TenantID,
		AppID:    req.AppID,
		Subject:  req.Subject,
		Scopes:   []string{"resolve"},
		TTL:      req.TTL,
		Files:    []biz.RunFileRef{file},
	})
	if err != nil {
		return nil, err
	}
	resolved, err := g.grants.Resolve(ctx, grant.Grant, apiv1.ResolveFilesRequest{
		Files: ptr.Deref(fileGrantRefs([]biz.RunFileRef{file})),
	})
	if err != nil {
		return nil, mapFileGrantError(err)
	}
	if resolved == nil || len(resolved.Files) != 1 ||
		resolved.Files[0].Id != req.FileID.String() || ptr.Deref(resolved.Files[0].Kind) != gen.FileKind(req.Kind) {
		return nil, fmt.Errorf("%w: dify returned an unexpected resolved file", biz.ErrFileGrantUnavailable)
	}
	if !resolved.Files[0].Ok {
		return nil, biz.ErrRunFileNotFound
	}

	location, err := url.Parse(ptr.Deref(resolved.Files[0].InternalUrl))
	if err != nil || location.Path != "/files/appdeploy/"+req.FileID.String()+"/content" {
		return nil, fmt.Errorf("%w: dify returned an invalid internal file URL", biz.ErrFileGrantUnavailable)
	}
	token := location.Query().Get("token")
	if token == "" {
		return nil, fmt.Errorf("%w: dify returned an invalid internal file URL", biz.ErrFileGrantUnavailable)
	}
	response, err := g.grants.Content(ctx, req.FileID.String(), token)
	if err != nil {
		return nil, mapFileGrantError(err)
	}
	return &biz.ServiceAPIFile{
		Body:         response.Body,
		Name:         ptr.Deref(resolved.Files[0].Name),
		MIMEType:     ptr.Deref(resolved.Files[0].MimeType),
		Extension:    ptr.Deref(resolved.Files[0].Extension),
		Size:         int64(ptr.Deref(resolved.Files[0].Size)),
		AsAttachment: req.AsAttachment,
	}, nil
}

func fileGrantRefs(files []biz.RunFileRef) *[]gen.FileGrantFileRef {
	if len(files) == 0 {
		return nil
	}
	refs := make([]gen.FileGrantFileRef, len(files))
	for i, file := range files {
		refs[i] = gen.FileGrantFileRef{Id: file.ID.String(), Kind: gen.FileKind(file.Kind)}
	}
	return &refs
}

// grantedOptionalRunFiles keeps only what Dify vouched for. An entry Dify
// refused carries no descriptor to keep, and refusing one is the expected
// outcome for a file deleted since the turn that used it.
func grantedOptionalRunFiles(files []gen.ResolvedFileResponse) ([]biz.RunFile, error) {
	var granted []biz.RunFile
	for _, file := range files {
		if !file.Ok {
			continue
		}
		described, err := grantedRunFiles([]gen.FileGrantFileMetadata{{
			Id:        file.Id,
			Kind:      ptr.Deref(file.Kind),
			Name:      ptr.Deref(file.Name),
			Extension: ptr.Deref(file.Extension),
			MimeType:  file.MimeType,
			Size:      ptr.Deref(file.Size),
		}})
		if err != nil {
			return nil, err
		}
		granted = append(granted, described...)
	}
	return granted, nil
}

func grantedRunFiles(files []gen.FileGrantFileMetadata) ([]biz.RunFile, error) {
	granted := make([]biz.RunFile, len(files))
	for i, file := range files {
		fileID, err := uuid.Parse(file.Id)
		if err != nil {
			return nil, fmt.Errorf("dify returned an unexpected file id")
		}
		kind := biz.RunFileKind(file.Kind)
		if !kind.Valid() {
			return nil, fmt.Errorf("dify returned an unexpected file kind %q", file.Kind)
		}
		granted[i] = biz.RunFile{
			ID:        fileID,
			Kind:      kind,
			Name:      file.Name,
			Extension: file.Extension,
			MIMEType:  ptr.Deref(file.MimeType),
			Size:      int64(file.Size),
		}
	}
	return granted, nil
}

func mapFileGrantError(err error) error {
	var httpErr *difyutils.HTTPError
	if !errors.As(err, &httpErr) {
		return fmt.Errorf("%w: %w", biz.ErrFileGrantUnavailable, err)
	}
	switch httpErr.Code {
	case fileGrantErrorFileNotFound:
		return biz.ErrRunFileNotFound
	case fileGrantErrorAppNotFound:
		return biz.ErrAppNotFound
	case fileGrantErrorInvalidSubject, fileGrantErrorInvalidRequest:
		return fmt.Errorf("%w: %w", biz.ErrInvalidArgument, err)
	default:
		return fmt.Errorf("%w: %w", biz.ErrFileGrantUnavailable, err)
	}
}
