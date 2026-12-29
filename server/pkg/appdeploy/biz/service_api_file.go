package biz

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"
)

type ServiceAPIFileQuery struct {
	TenantID     uuid.UUID
	AppID        uuid.UUID
	Subject      string
	FileID       uuid.UUID
	Kind         RunFileKind
	AsAttachment bool
	TTL          time.Duration
}

type ServiceAPIFile struct {
	Body         io.ReadCloser
	Name         string
	MIMEType     string
	Extension    string
	Size         int64
	AsAttachment bool
}

type ServiceAPIFileUsecase struct {
	files DifyFileGrantRepo
}

func NewServiceAPIFileUsecase(files DifyFileGrantRepo) *ServiceAPIFileUsecase {
	return &ServiceAPIFileUsecase{files: files}
}

const serviceAPIFileGrantTTL = 5 * time.Minute

func (uc *ServiceAPIFileUsecase) Open(
	ctx context.Context,
	ref DeploymentRef,
	user string,
	fileID uuid.UUID,
	kind RunFileKind,
	asAttachment bool,
) (*ServiceAPIFile, error) {
	subject, err := newSubject(ref.EnvironmentID, RunPrincipal{Type: RunPrincipalServiceAPIUser, ServiceAPIUser: user})
	if err != nil {
		return nil, err
	}
	return uc.files.OpenServiceAPIFile(ctx, ServiceAPIFileQuery{
		TenantID:     ref.TenantID,
		AppID:        ref.AppID,
		Subject:      subject.encoded,
		FileID:       fileID,
		Kind:         kind,
		AsAttachment: asAttachment,
		TTL:          serviceAPIFileGrantTTL,
	})
}
