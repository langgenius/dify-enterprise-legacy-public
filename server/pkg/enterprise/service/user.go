package service

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	commonpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	berror "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/util/contextkeys"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const maxLoginBodyBytes = 4 << 10

type UserService struct {
	v1.UnimplementedEnterpriseUserServer
	uc           *biz.UserUsecase
	muc          *biz.MFAUsecase
	cu           *CookieUsecase
	policy       *biz.PasswordPolicyUsecase
	sysConfig    *biz.SysConfigUsecase
	sessionStore auth.SessionStore
}

func NewUserService(uc *biz.UserUsecase, muc *biz.MFAUsecase, cu *CookieUsecase, policy *biz.PasswordPolicyUsecase, sysConfig *biz.SysConfigUsecase, sessionStore auth.SessionStore) *UserService {
	return &UserService{
		uc:           uc,
		muc:          muc,
		cu:           cu,
		policy:       policy,
		sysConfig:    sysConfig,
		sessionStore: sessionStore,
	}
}

func (u *UserService) CurrentUser(ctx context.Context, req *v1.CurrentUserReq) (*v1.CurrentUserReply, error) {
	user, err := u.uc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	return &v1.CurrentUserReply{
		Id:                user.ID,
		Name:              user.Name,
		Email:             user.Email,
		InterfaceLanguage: user.InterfaceLanguage,
		Timezone:          user.Timezone,
	}, nil
}

func (u *UserService) CheckPasswordStatus(ctx context.Context, req *v1.CheckPasswordStatusReq) (*v1.CheckPasswordStatusReply, error) {
	// Get current user from cookie token (via middleware)
	user, err := u.uc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	// Get current password policy
	policy, err := u.policy.Current(ctx)
	if err != nil {
		return nil, err
	}

	// Compute password change requirement (pass empty string for password since we're checking from stored metrics)
	requireChange, reason, daysToExpire := u.uc.EvaluatePasswordStatus(ctx, user, policy, "")

	// Convert biz enum to proto enum
	protoReason := toProtoPasswordChangeReason(reason)

	// Build user-friendly message
	var message string
	if requireChange {
		switch reason {
		case biz.PasswordChangeReasonTemp:
			message = "You must change your temporary password"
		case biz.PasswordChangeReasonExpired:
			message = "Your password has expired, please change it"
		case biz.PasswordChangeReasonPolicy:
			message = "Your password does not meet current policy requirements"
		}
	} else if daysToExpire > 0 && daysToExpire <= 7 {
		message = "Your password will expire soon"
	}

	return &v1.CheckPasswordStatusReply{
		RequirePasswordChange: requireChange,
		ChangeReason:          protoReason,
		DaysToExpire:          daysToExpire,
		Message:               message,
	}, nil
}

func (u *UserService) ResetPassword(ctx context.Context, req *v1.ResetPasswordReq) (*v1.ResetPasswordReply, error) {
	err := u.uc.UpdatePassword(ctx, &biz.UpdatePasswordReq{
		CurrentPassword: req.CurrentPassword,
		NewPassword:     req.NewPassword,
		ConfirmPassword: req.ConfirmPassword,
	})
	if err != nil {
		return nil, err
	}
	return &v1.ResetPasswordReply{
		Message: "ok",
	}, nil
}

func (u *UserService) ResetUserPassword(ctx context.Context, req *v1.ResetUserPasswordReq) (*v1.ResetUserPasswordReply, error) {
	password, err := u.uc.ResetUserPassword(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.ResetUserPasswordReply{
		Id:       req.Id,
		Password: password,
	}, nil
}

func (u *UserService) ListUsers(ctx context.Context, req *v1.ListUsersReq) (*v1.ListUsersReply, error) {
	us, pagination, err := u.uc.List(ctx, biz.NewListOption(
		pagination.PageOption{
			PageNumber:    req.PageNumber,
			ResultPerPage: req.ResultsPerPage,
		},
		&biz.Selector{
			Email:  req.Email,
			Status: req.Status,
		},
	))
	if err != nil {
		return nil, err
	}
	accounts := []*v1.AccountDetail{}

	for _, v := range us.Items {
		accounts = append(accounts, &v1.AccountDetail{
			Account: &v1.Account{
				Id:    v.ID,
				Name:  v.Name,
				Email: v.Email,
			},
			Status:    v.Status,
			CreatedAt: timestamppb.New(v.CreatedAt),
			LastActiveAt: func() *timestamppb.Timestamp {
				if v.LastActiveAt == nil {
					return nil
				}
				return timestamppb.New(*v.LastActiveAt)
			}(),
		})
	}
	return &v1.ListUsersReply{
		Data: accounts,
		Pagination: &commonpb.Pagination{
			TotalCount:  pagination.TotalCount,
			PerPage:     pagination.PerPage,
			CurrentPage: pagination.CurrentPage,
			TotalPages:  pagination.TotalPages,
		},
	}, nil
}

func (u *UserService) GetUser(ctx context.Context, req *v1.GetUserReq) (*v1.GetUserReply, error) {
	user, err := u.uc.Get(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.GetUserReply{
		Account: &v1.AccountDetail{
			Account: &v1.Account{
				Id:    user.ID,
				Email: user.Email,
				Name:  user.Name,
			},
			Status:    user.Status,
			CreatedAt: timestamppb.New(user.CreatedAt),
			LastActiveAt: func() *timestamppb.Timestamp {
				if user.LastActiveAt == nil {
					return nil
				}
				return timestamppb.New(*user.LastActiveAt)
			}(),
		},
	}, nil
}

func (u *UserService) CreateUser(ctx context.Context, req *v1.CreateUserReq) (*v1.CreateUserReply, error) {
	newUser, err := u.uc.Create(ctx, biz.UserMeta{
		Name:   req.Name,
		Email:  req.Email,
		Status: req.Status,
	})
	if err != nil {
		return nil, err
	}
	return &v1.CreateUserReply{
		Id:       newUser.ID,
		Password: newUser.Password,
	}, nil
}

func (u *UserService) UpdateUser(ctx context.Context, req *v1.UpdateUserReq) (*v1.UpdateUserReply, error) {
	err := u.uc.Update(ctx, &biz.User{
		ID:     req.Id,
		Name:   req.Name,
		Email:  req.Email,
		Status: req.Status,
	})
	if err != nil {
		return nil, err
	}
	return &v1.UpdateUserReply{
		Account: &v1.AccountDetail{
			Account: &v1.Account{
				Id:    req.Id,
				Email: req.Email,
				Name:  req.Name,
			},
			Status: req.Status,
		},
	}, nil

}

func (u *UserService) DeleteUser(ctx context.Context, req *v1.DeleteUserReq) (*v1.DeleteUserReply, error) {
	user, err := u.uc.Delete(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.DeleteUserReply{
		Account: &v1.Account{
			Id:    user.ID,
			Email: user.Email,
			Name:  user.Name,
		},
	}, nil
}

// extractIPFromHeader returns the client IP set by the gateway, or "" if there is none
func extractIPFromHeader(h http.Header) string {
	if xff := h.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	if rip := h.Get("X-Real-IP"); rip != "" {
		return rip
	}
	return ""
}

// Login is an HTTP handler that performs login and sets authentication cookies
func (u *UserService) Login() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		ctx := context.WithValue(r.Context(), contextkeys.ClientIPKey, extractIPFromHeader(r.Header))
		var err error
		var req v1.LoginReq
		var token string
		var mfaRequired bool
		var mfaSetup bool
		var user *biz.User
		var sessionID string

		// Check if email password login is enabled
		setting, err := u.sysConfig.GetSystemUserSetting(ctx)
		if err != nil {
			goto RESPOND
		}
		if !setting.EnableEmailPasswordLogin {
			err = berror.ErrorEmailPasswordLoginDisabled
			goto RESPOND
		}

		// Parse request body
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		if err = json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		// Perform login
		user, err = u.uc.Login(ctx, &biz.LoginReq{
			Email:           req.Email,
			EncodedPassword: req.Password,
		})
		if err != nil {
			goto RESPOND
		}

		// Check MFA status
		mfaRequired, err = u.muc.IsMFAEnabled(ctx, user.ID)
		if err != nil {
			goto RESPOND
		}

		mfaSetup, err = u.muc.IsIndividualMFASetup(ctx, user.ID)
		if err != nil {
			goto RESPOND
		}

		// Create session and generate token
		{
			authSettings, authErr := u.sysConfig.GetAuthentication(ctx, false)
			if authErr != nil {
				err = authErr
				goto RESPOND
			}
			sessionTTL := authSettings.DashboardSettings.GetSessionTimeout()
			sessionID, err = u.sessionStore.CreateSession(ctx, user.ID, auth.LoginMethodPassword, sessionTTL)
			if err != nil {
				goto RESPOND
			}
		}

		token, err = u.muc.GetLoginTokenByMFAStatus(ctx, user.ID, sessionID)
		if err != nil {
			goto RESPOND
		}
	RESPOND:
		// error response matters!
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			kErr, ok := err.(*kratosErrors.Error)
			if ok {
				w.WriteHeader(int(kErr.Code))
				json.NewEncoder(w).Encode(err)
			} else {
				w.WriteHeader(http.StatusInternalServerError)
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}

		// Set authentication cookie
		u.cu.SetCsrfToken(ctx, r, w, Dashboard, user.ID)
		u.cu.SetCookie(r, w, token, "", Dashboard)
		response := map[string]any{
			"mfaRequired": mfaRequired,
			"mfaSetup":    mfaSetup,
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	})
}

func (u *UserService) Logout() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		// Delete session from Redis before clearing cookies
		tokenVerifier := auth.FromCookieOrHeader().
			WithKey(u.cu.secretKey).
			WithVerifier(auth.ValidateDynamic)
		claims, err := tokenVerifier.VerifyAccessToken(r.Header)
		if err == nil {
			sessionID, _ := auth.ExtractSessionIDFromClaims(claims)
			if sessionID != "" {
				_ = u.sessionStore.DeleteSession(r.Context(), sessionID)
			}
		}

		u.cu.DeleteTokens(r, w)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]any{"message": "Logged out successfully"})
	})
}

func toProtoPasswordChangeReason(reason biz.PasswordChangeReason) v1.PasswordChangeReason {
	switch reason {
	case biz.PasswordChangeReasonTemp:
		return v1.PasswordChangeReason_PASSWORD_CHANGE_REASON_TEMP
	case biz.PasswordChangeReasonExpired:
		return v1.PasswordChangeReason_PASSWORD_CHANGE_REASON_EXPIRED
	case biz.PasswordChangeReasonPolicy:
		return v1.PasswordChangeReason_PASSWORD_CHANGE_REASON_POLICY
	default:
		return v1.PasswordChangeReason_PASSWORD_CHANGE_REASON_UNSPECIFIED
	}
}
