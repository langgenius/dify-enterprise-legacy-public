package biz_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type serviceAPIFileRepoStub struct {
	biz.DifyFileGrantRepo
	request biz.ServiceAPIFileQuery
	file    *biz.ServiceAPIFile
}

func (s *serviceAPIFileRepoStub) OpenServiceAPIFile(
	_ context.Context,
	request biz.ServiceAPIFileQuery,
) (*biz.ServiceAPIFile, error) {
	s.request = request
	return s.file, nil
}

func TestServiceAPIFileUsecaseOpenUsesServiceAPIUserSubject(t *testing.T) {
	t.Parallel()

	fileID := uuid.New()
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	reader := &serviceAPIFileRepoStub{file: &biz.ServiceAPIFile{Body: io.NopCloser(strings.NewReader("body"))}}
	uc := biz.NewServiceAPIFileUsecase(reader)

	file, err := uc.Open(t.Context(), ref, "alice", fileID, biz.RunFileKindTool, true)

	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, file.Body.Close()) })
	require.Equal(t, ref.TenantID, reader.request.TenantID)
	require.Equal(t, ref.AppID, reader.request.AppID)
	require.Equal(t, fileID, reader.request.FileID)
	require.Equal(t, biz.RunFileKindTool, reader.request.Kind)
	require.True(t, reader.request.AsAttachment)
	require.NotEmpty(t, reader.request.Subject)
}

func TestServiceAPIFileUsecaseOpenRejectsEmptyUser(t *testing.T) {
	t.Parallel()

	reader := &serviceAPIFileRepoStub{}
	uc := biz.NewServiceAPIFileUsecase(reader)

	_, err := uc.Open(
		t.Context(), biz.DeploymentRef{EnvironmentID: uuid.New()}, "", uuid.New(), biz.RunFileKindUpload, false,
	)

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}
