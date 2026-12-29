package service

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

const accessModeAppID = "f96de4c6-a0fe-46b0-b08b-b5b9dbf82fff"

type fakeAccessModeAppRepo struct {
	app.AppRepo
}

func (fakeAccessModeAppRepo) GetAppCodeByID(context.Context, string) (string, error) {
	return "app-code-1", nil
}

type fakeAccessModeSettingRepo struct {
	biz.WebAppSettingRepo
	saved *biz.WebAppAccess
}

func (f *fakeAccessModeSettingRepo) SaveAccess(_ context.Context, change *biz.WebAppAccess) error {
	f.saved = change
	return nil
}

func (*fakeAccessModeSettingRepo) List(context.Context, *biz.WebAppSettingSelector, int, int) ([]*biz.WebAppSetting, error) {
	return []*biz.WebAppSetting{{AppID: accessModeAppID, AccessMode: access.ModePrivate.String()}}, nil
}

func newWebAppServiceForAccessModeTest() (*WebAppService, *fakeAccessModeSettingRepo) {
	settings := &fakeAccessModeSettingRepo{}
	wuc := biz.NewWebAppUsecase(slog.New(slog.DiscardHandler), nil, nil, nil, fakeAccessModeAppRepo{}, settings, nil, nil, nil, nil, nil)
	return NewWebAppService(nil, wuc, nil), settings
}

func TestInnerUpdateAccessMode_SavesTheModeWithItsSubjects(t *testing.T) {
	svc, settings := newWebAppServiceForAccessModeTest()

	_, err := svc.InnerUpdateAccessMode(t.Context(), &v1.UpdateAccessModeReq{
		AppId:      accessModeAppID,
		AccessMode: access.ModePrivate.String(),
		Subjects: []*v1.Subject{
			{SubjectId: "group-1", SubjectType: access.SubjectTypeGroup.String()},
			{SubjectId: "account-1", SubjectType: access.SubjectTypeAccount.String()},
		},
	})

	require.NoError(t, err)
	require.Equal(t, &biz.WebAppAccess{
		AppID:   accessModeAppID,
		AppCode: "app-code-1",
		Mode:    access.ModePrivate,
		Subjects: []*biz.Subject{
			{SubjectID: "group-1", SubjectType: access.SubjectTypeGroup.String()},
			{SubjectID: "account-1", SubjectType: access.SubjectTypeAccount.String()},
		},
	}, settings.saved)
}

func TestInnerUpdateAccessMode_RefusesUnknownValues(t *testing.T) {
	for name, req := range map[string]*v1.UpdateAccessModeReq{
		"no mode":      {AppId: accessModeAppID},
		"unknown mode": {AppId: accessModeAppID, AccessMode: "friends"},
		"unknown subject type": {
			AppId:      accessModeAppID,
			AccessMode: access.ModePrivate.String(),
			Subjects:   []*v1.Subject{{SubjectId: "x", SubjectType: "robot"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			svc, settings := newWebAppServiceForAccessModeTest()
			_, err := svc.InnerUpdateAccessMode(t.Context(), req)
			require.Equal(t, http.StatusBadRequest, kratoserrors.Code(err))
			require.Nil(t, settings.saved)
		})
	}
}

func TestInnerBatchGetWebAppAccessModesByID_UnsetAppReadsAsPublic(t *testing.T) {
	svc, _ := newWebAppServiceForAccessModeTest()

	res, err := svc.InnerBatchGetWebAppAccessModesByID(context.Background(), &v1.InnerBatchGetWebAppAccessModesByIDReq{
		AppIds: []string{accessModeAppID, "app-without-setting"},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		accessModeAppID:       access.ModePrivate.String(),
		"app-without-setting": access.ModePublic.String(),
	}
	if !maps.Equal(res.AccessModes, want) {
		t.Fatalf("access modes = %v, want %v", res.AccessModes, want)
	}
}
