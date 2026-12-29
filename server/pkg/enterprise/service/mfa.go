package service

import (
	"context"
	"encoding/json"
	"net/http"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type MFAService struct {
	v1.UnimplementedEnterpriseMFAServer
	muc *biz.MFAUsecase
	uuc *biz.UserUsecase
	buc *biz.BrandingUsecase
	cu  *CookieUsecase
}

func NewMFAService(muc *biz.MFAUsecase, uuc *biz.UserUsecase, buc *biz.BrandingUsecase, cu *CookieUsecase) *MFAService {
	return &MFAService{
		muc: muc,
		uuc: uuc,
		buc: buc,
		cu:  cu,
	}
}

func (ms *MFAService) GetMFAInfo(ctx context.Context, _ *emptypb.Empty) (*v1.GetMFAInfoReply, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	userEnabledMFA, err := ms.muc.IsIndividualMFAEnabled(ctx, currUser.ID)
	if err != nil {
		return nil, err
	}

	userSetupMFA, err := ms.muc.IsIndividualMFASetup(ctx, currUser.ID)
	if err != nil {
		return nil, err
	}

	globalEnabledMFA, err := ms.muc.IsGlobalMFAEnabled(ctx)
	if err != nil {
		return nil, err
	}

	return &v1.GetMFAInfoReply{
		UserEnabled:   userEnabledMFA,
		UserSetup:     userSetupMFA,
		GlobalEnabled: globalEnabledMFA,
	}, nil

}

func (ms *MFAService) GetMFAEnrollInfo(ctx context.Context, _ *emptypb.Empty) (*v1.MFAGetEnrollInfoRes, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}
	branding, err := ms.buc.GetBrandingInfo(ctx)
	if err != nil {
		return nil, err
	}

	infoRes, err := ms.muc.GetEnrollMFAInfo(ctx, currUser, branding.ApplicationTitle) // TODO: verify this
	if err != nil {
		return nil, err
	}

	return &v1.MFAGetEnrollInfoRes{
		QrCode: infoRes.QRCode,
		Secret: infoRes.Secret,
	}, nil
}

func (ms *MFAService) MFAEnroll(ctx context.Context, req *v1.MFAEnrollReq) (*v1.MFAEnrollRes, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	branding, err := ms.buc.GetBrandingInfo(ctx)
	if err != nil {
		return nil, err
	}

	sessionID := auth.SessionIDFromContext(ctx)
	enrollRes, err := ms.muc.MFAEnroll(ctx, &biz.MFAEnrollReq{Code: req.Code}, currUser, sessionID, branding.ApplicationTitle)
	if err != nil {
		return nil, err
	}

	return &v1.MFAEnrollRes{
		Token: enrollRes.Token,
	}, nil
}

func (ms *MFAService) MFAModify(ctx context.Context, req *v1.MFAEnrollReq) (*v1.MFAModifyRes, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	branding, err := ms.buc.GetBrandingInfo(ctx)
	if err != nil {
		return nil, err
	}

	sessionID := auth.SessionIDFromContext(ctx)
	modifyRes, err := ms.muc.MFAModify(ctx, &biz.MFAEnrollReq{Code: req.Code}, currUser, sessionID, branding.ApplicationTitle)
	if err != nil {
		return nil, err
	}

	return &v1.MFAModifyRes{
		Message: modifyRes,
	}, nil
}

func (ms *MFAService) MFAUnenroll(ctx context.Context, _ *emptypb.Empty) (*v1.MFADeleteRes, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	branding, err := ms.buc.GetBrandingInfo(ctx)
	if err != nil {
		return nil, err
	}

	sessionID := auth.SessionIDFromContext(ctx)
	token, err := ms.muc.UnenrollMFA(ctx, currUser, sessionID, branding.ApplicationTitle)
	if err != nil {
		return nil, err
	}

	return &v1.MFADeleteRes{
		Token: token,
	}, nil
}

func (ms *MFAService) MFADeleteBackupCodes(ctx context.Context, _ *emptypb.Empty) (*v1.MFADeleteBackupCodesRes, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	err = ms.muc.DeleteBackupCodes(ctx, currUser.ID)
	if err != nil {
		return nil, err
	}

	return &v1.MFADeleteBackupCodesRes{
		Message: "success",
	}, nil
}

func (ms *MFAService) MFADownloadBackupCodesSummary(ctx context.Context, _ *emptypb.Empty) (*v1.MFADownloadBackupCodesSummaryRes, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	summary, err := ms.muc.GetDownloadBackupCodesSummary(ctx, currUser)
	if err != nil {
		return nil, err
	}

	return &v1.MFADownloadBackupCodesSummaryRes{
		Content: summary,
	}, nil
}

func (ms *MFAService) MFAGetBackupCodes(ctx context.Context, _ *emptypb.Empty) (*v1.MFABackupCodesRes, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	backupCodes, err := ms.muc.GetBackupCodes(ctx, currUser.ID)
	if err != nil {
		return nil, err
	}

	ret := &v1.MFABackupCodesRes{
		Codes:       backupCodes.Codes,
		ValidCounts: backupCodes.ValidCounts,
	}
	if len(backupCodes.Codes) > 0 {
		ret.CreatedAt = timestamppb.New(backupCodes.CreatedAt)
	}

	return ret, nil
}

func (ms *MFAService) MFAGetNewBackupCodes(ctx context.Context, _ *emptypb.Empty) (*v1.MFABackupCodesRes, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	branding, err := ms.buc.GetBrandingInfo(ctx)
	if err != nil {
		return nil, err
	}

	backupCodes, err := ms.muc.RefreshBackupCodes(ctx, currUser, branding.ApplicationTitle)
	if err != nil {
		return nil, err
	}

	ret := &v1.MFABackupCodesRes{
		Codes:       backupCodes.Codes,
		ValidCounts: backupCodes.ValidCounts,
	}
	if len(backupCodes.Codes) > 0 {
		ret.CreatedAt = timestamppb.New(backupCodes.CreatedAt)
	}

	return ret, nil
}

func (ms *MFAService) UpdateMFAStatusGlobal(ctx context.Context, req *v1.UpdateMFAStatusReq) (*v1.UpdateMFAStatusRes, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	branding, err := ms.buc.GetBrandingInfo(ctx)
	if err != nil {
		return nil, err
	}

	err = ms.muc.SetGlobalMFAStatus(ctx, currUser.ID, req.Enabled, branding.ApplicationTitle)
	if err != nil {
		return nil, err
	}

	return &v1.UpdateMFAStatusRes{
		Message: "success",
	}, nil
}

func (ms *MFAService) UpdateMFAStatusUser(ctx context.Context, req *v1.UpdateMFAStatusReq) (*v1.UpdateMFAStatusRes, error) {
	currUser, err := ms.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	branding, err := ms.buc.GetBrandingInfo(ctx)
	if err != nil {
		return nil, err
	}

	err = ms.muc.SetIndividualMFAStatus(ctx, currUser, req.Enabled, branding.ApplicationTitle)
	if err != nil {
		return nil, err
	}

	return &v1.UpdateMFAStatusRes{
		Message: "success",
	}, nil
}

func (ms *MFAService) MFAVerify() http.Handler {
	type MfaVerifyReq struct {
		Code     string       `json:"code"`
		CodeType biz.CodeType `json:"codeType"`
	}

	type MfaVerifyRes struct {
		Token string `json:"token"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		tokenValidator := auth.FromCookieOrHeader().
			WithKey(ms.cu.secretKey).
			WithVerifier(auth.ValidateDynamic)
		ctx, errAccessToken := tokenValidator.VerifyAccessTokenWithContext(ctx, r.Header)
		if errAccessToken != nil {
			ms.handleError(w, errAccessToken)
			return
		}

		var req MfaVerifyReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			ms.handleError(w, err)
			return
		}

		currUser, err := ms.uuc.CurrentUser(ctx)
		if err != nil {
			ms.handleError(w, err)
			return
		}

		sessionID := auth.SessionIDFromContext(ctx)
		verifyRes, err := ms.muc.MFAVerify(ctx, &biz.MFAVerifyReq{Code: req.Code, Type: req.CodeType}, currUser.ID, sessionID)
		if err != nil {
			ms.handleError(w, err)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		ms.cu.SetCookie(r, w, verifyRes.Token, "", Dashboard)
		json.NewEncoder(w).Encode(&MfaVerifyRes{
			Token: verifyRes.Token,
		})
	})
}

func (ms *MFAService) handleError(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	kErr, ok := err.(*kratosErrors.Error)
	if ok {
		w.WriteHeader(int(kErr.Code))
		json.NewEncoder(w).Encode(err)
	} else {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{
			"code":    http.StatusInternalServerError,
			"reason":  "INTERNAL_ERROR",
			"message": err.Error(),
		})
	}
}
