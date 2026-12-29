package data

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	difyutils "github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

type fileGrantsStub struct {
	mintRequest    gen.FileGrantMintPayload
	minted         *gen.FileGrantMintResponse
	mintErr        error
	resolveGrant   string
	resolveRequest apiv1.ResolveFilesRequest
	resolved       *apiv1.ResolvedFiles
	resolveErr     error
	contentFileID  string
	contentToken   string
	content        *http.Response
	contentErr     error
}

func (s *fileGrantsStub) Resolve(
	_ context.Context,
	grant string,
	request apiv1.ResolveFilesRequest,
) (*apiv1.ResolvedFiles, error) {
	s.resolveGrant = grant
	s.resolveRequest = request
	return s.resolved, s.resolveErr
}

func (s *fileGrantsStub) Mint(
	_ context.Context,
	request gen.FileGrantMintPayload,
) (*gen.FileGrantMintResponse, error) {
	s.mintRequest = request
	return s.minted, s.mintErr
}

func (s *fileGrantsStub) Content(
	_ context.Context,
	fileID string,
	token string,
) (*http.Response, error) {
	s.contentFileID = fileID
	s.contentToken = token
	return s.content, s.contentErr
}

func TestDifyFileGrantsMintForwardsOwnerAndFiles(t *testing.T) {
	fileID := uuid.New()
	stub := &fileGrantsStub{minted: &gen.FileGrantMintResponse{
		Grant:     "grant-token",
		ExpiresAt: 1754800000,
		Limits:    gen.FileGrantLimits{FileSizeLimit: 15, BatchCountLimit: 5},
		Files: []gen.FileGrantFileMetadata{{
			Id:        fileID.String(),
			Kind:      gen.FileKindUpload,
			Name:      "contract.pdf",
			Extension: "pdf",
			MimeType:  new("application/pdf"),
			Size:      1024,
		}},
	}}
	grants := &difyFileGrants{grants: stub}
	request := biz.MintFileGrantCmd{
		TenantID:    uuid.New(),
		AppID:       uuid.New(),
		Subject:     "adp1.subject",
		IsAnonymous: true,
		Scopes:      []string{"resolve", "produce"},
		TTL:         1205 * time.Second,
		RunDeadline: time.Unix(1754799000, 0).UTC(),
		Files:       []biz.RunFileRef{{ID: fileID, Kind: biz.RunFileKindUpload}},
	}

	grant, err := grants.MintFileGrant(t.Context(), request)

	require.NoError(t, err)
	require.Equal(t, request.TenantID.String(), stub.mintRequest.TenantId)
	require.Equal(t, request.AppID.String(), stub.mintRequest.AppId)
	require.Equal(t, "adp1.subject", stub.mintRequest.Subject)
	require.Equal(t, new(true), stub.mintRequest.IsAnonymous)
	require.Equal(t, []gen.FileGrantScope{gen.FileGrantScopeResolve, gen.FileGrantScopeProduce}, stub.mintRequest.Scopes)
	require.Equal(t, 1205, stub.mintRequest.TtlSeconds)
	require.Equal(t, new(1754799000), stub.mintRequest.RunDeadline)
	require.Equal(t, &[]gen.FileGrantFileRef{{Id: fileID.String(), Kind: gen.FileKindUpload}}, stub.mintRequest.FileIds)
	require.Equal(t, &biz.FileGrant{
		Grant:     "grant-token",
		ExpiresAt: time.Unix(1754800000, 0).UTC(),
		Limits:    biz.RunFileLimits{FileSizeLimit: 15, BatchCountLimit: 5},
		Files: []biz.RunFile{{
			ID:        fileID,
			Kind:      biz.RunFileKindUpload,
			Name:      "contract.pdf",
			Extension: "pdf",
			MIMEType:  "application/pdf",
			Size:      1024,
		}},
	}, grant)
}

func TestDifyFileGrantsMintClassifiesErrors(t *testing.T) {
	tests := map[string]struct {
		err  error
		want error
	}{
		"file not found": {
			err:  &difyutils.HTTPError{StatusCode: http.StatusNotFound, Code: "file_not_found"},
			want: biz.ErrRunFileNotFound,
		},
		"app not found": {
			err:  &difyutils.HTTPError{StatusCode: http.StatusNotFound, Code: "app_not_found"},
			want: biz.ErrAppNotFound,
		},
		"invalid subject": {
			err:  &difyutils.HTTPError{StatusCode: http.StatusBadRequest, Code: "invalid_subject"},
			want: biz.ErrInvalidArgument,
		},
		"invalid request": {
			err:  &difyutils.HTTPError{StatusCode: http.StatusBadRequest, Code: "invalid_request"},
			want: biz.ErrInvalidArgument,
		},
		"ttl too long": {
			err:  &difyutils.HTTPError{StatusCode: http.StatusBadRequest, Code: "grant_ttl_too_long"},
			want: biz.ErrFileGrantUnavailable,
		},
		"upstream failure": {
			err:  &difyutils.HTTPError{StatusCode: http.StatusBadGateway},
			want: biz.ErrFileGrantUnavailable,
		},
		"transport failure": {
			err:  errors.New("connection refused"),
			want: biz.ErrFileGrantUnavailable,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			grants := &difyFileGrants{grants: &fileGrantsStub{mintErr: test.err}}

			_, err := grants.MintFileGrant(t.Context(), biz.MintFileGrantCmd{Subject: "adp1.subject"})

			require.ErrorIs(t, err, test.want)
		})
	}
}

func TestDifyFileGrantsMintRejectsUnusableFileMetadata(t *testing.T) {
	tests := map[string]gen.FileGrantFileMetadata{
		"unparseable id": {Id: "not-a-uuid", Kind: gen.FileKindUpload},
		"unknown kind":   {Id: uuid.NewString(), Kind: "attachment"},
	}
	for name, file := range tests {
		t.Run(name, func(t *testing.T) {
			grants := &difyFileGrants{grants: &fileGrantsStub{
				minted: &gen.FileGrantMintResponse{
					Grant: "grant-token", Files: []gen.FileGrantFileMetadata{file},
				},
			}}

			_, err := grants.MintFileGrant(t.Context(), biz.MintFileGrantCmd{Subject: "adp1.subject"})

			require.Error(t, err)
		})
	}
}

func TestDifyFileGrantsMintKeepsOnlyTheOptionalFilesDifyVouchedFor(t *testing.T) {
	keptID, goneID := uuid.New(), uuid.New()
	stub := &fileGrantsStub{minted: &gen.FileGrantMintResponse{
		Grant: "grant-token",
		OptionalFiles: []gen.ResolvedFileResponse{
			{
				Id: keptID.String(), Kind: new(gen.FileKindUpload), Name: new("kept.pdf"), Extension: new("pdf"), Size: new(2048),
				Ok: true,
			},
			{
				Id:    goneID.String(),
				Error: new("file_not_found"),
			},
		},
	}}
	grants := &difyFileGrants{grants: stub}

	grant, err := grants.MintFileGrant(t.Context(), biz.MintFileGrantCmd{
		Subject: "adp1.subject",
		OptionalFiles: []biz.RunFileRef{
			{ID: keptID, Kind: biz.RunFileKindUpload},
			{ID: goneID, Kind: biz.RunFileKindUpload},
		},
	})

	require.NoError(t, err)
	require.Equal(t, &[]gen.FileGrantFileRef{
		{Id: keptID.String(), Kind: gen.FileKindUpload},
		{Id: goneID.String(), Kind: gen.FileKindUpload},
	}, stub.mintRequest.OptionalFileIds)
	require.Nil(t, stub.mintRequest.FileIds)
	require.Equal(t, []biz.RunFile{{
		ID: keptID, Kind: biz.RunFileKindUpload, Name: "kept.pdf", Extension: "pdf", Size: 2048,
	}}, grant.OptionalFiles)
}

func TestDifyFileGrantsResolveChatMessageFileURLMintsAndResolves(t *testing.T) {
	fileID := uuid.New()
	stub := &fileGrantsStub{
		minted: mintedGrant(fileID, gen.FileKindUpload),
		resolved: &apiv1.ResolvedFiles{Files: []gen.ResolvedFileResponse{{
			Id: fileID.String(), Ok: true, Kind: new(gen.FileKindUpload), Url: new("https://files.example.com/content?token=fresh"),
		}}},
	}
	grants := &difyFileGrants{grants: stub}
	req := biz.ChatMessageFileResolveQuery{
		TenantID:    uuid.New(),
		AppID:       uuid.New(),
		Subject:     "adp1.subject",
		IsAnonymous: true,
		File:        biz.RunFileRef{ID: fileID, Kind: biz.RunFileKindUpload},
		TTL:         5 * time.Minute,
	}

	location, err := grants.ResolveChatMessageFileURL(t.Context(), req)

	require.NoError(t, err)
	require.Equal(t, "https://files.example.com/content?token=fresh", location)
	require.Equal(t, "grant-token", stub.resolveGrant)
	require.Equal(t, []gen.FileGrantScope{gen.FileGrantScopeResolve}, stub.mintRequest.Scopes)
	require.Equal(t, 300, stub.mintRequest.TtlSeconds)
	require.Equal(t, []gen.FileGrantFileRef{{Id: fileID.String(), Kind: gen.FileKindUpload}}, stub.resolveRequest.Files)
}

func TestDifyFileGrantsResolveChatMessageFileURLClassifiesFailure(t *testing.T) {
	fileID := uuid.New()
	tests := map[string]struct {
		resolved   *apiv1.ResolvedFiles
		resolveErr error
		want       error
	}{
		"file no longer exists": {
			resolved: &apiv1.ResolvedFiles{Files: []gen.ResolvedFileResponse{{
				Id: fileID.String(), Kind: new(gen.FileKindUpload), Error: new("not_found"),
			}}},
			want: biz.ErrRunFileNotFound,
		},
		"dify unavailable": {
			resolveErr: errors.New("connection refused"),
			want:       biz.ErrFileGrantUnavailable,
		},
		"invalid content URL": {
			resolved: &apiv1.ResolvedFiles{Files: []gen.ResolvedFileResponse{{
				Id: fileID.String(), Ok: true, Kind: new(gen.FileKindUpload), Url: new("javascript:alert(1)"),
			}}},
			want: biz.ErrFileGrantUnavailable,
		},
		"mismatched response": {
			resolved: &apiv1.ResolvedFiles{Files: []gen.ResolvedFileResponse{{
				Id: uuid.NewString(), Ok: true, Kind: new(gen.FileKindUpload), Url: new("https://files.example.com/content"),
			}}},
			want: biz.ErrFileGrantUnavailable,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			stub := &fileGrantsStub{
				minted:     mintedGrant(fileID, gen.FileKindUpload),
				resolved:   test.resolved,
				resolveErr: test.resolveErr,
			}
			grants := &difyFileGrants{grants: stub}

			_, err := grants.ResolveChatMessageFileURL(t.Context(), biz.ChatMessageFileResolveQuery{
				TenantID: uuid.New(), AppID: uuid.New(), Subject: "adp1.subject",
				File: biz.RunFileRef{ID: fileID, Kind: biz.RunFileKindUpload}, TTL: time.Minute,
			})

			require.ErrorIs(t, err, test.want)
		})
	}
}

func mintedGrant(fileID uuid.UUID, kind gen.FileKind) *gen.FileGrantMintResponse {
	return &gen.FileGrantMintResponse{
		Grant: "grant-token",
		Files: []gen.FileGrantFileMetadata{{Id: fileID.String(), Kind: kind}},
	}
}
