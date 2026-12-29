package biz

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log/slog"
	"math"
	"time"

	jwtv5 "github.com/golang-jwt/jwt/v5"
	"github.com/langgenius/dify-enterprise/pkg/account"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
	berror "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/util/contextkeys"
	"github.com/langgenius/dify-enterprise/pkg/util/password"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/pkg/errors"
)

type LoginReq struct {
	Email           string
	EncodedPassword string
}

// PasswordChangeReason represents why a password change is required
type PasswordChangeReason int

const (
	PasswordChangeReasonUnspecified PasswordChangeReason = iota
	PasswordChangeReasonTemp
	PasswordChangeReasonExpired
	PasswordChangeReasonPolicy
)

type User struct {
	ID                     string
	Name                   string
	Email                  string
	InterfaceLanguage      string
	Timezone               string
	Salt                   string
	Password               string
	Status                 string
	CreatedAt              time.Time
	LastActiveAt           *time.Time
	PasswordChangedAt      *time.Time
	PasswordIsTemporary    bool
	PasswordStrengthCipher string
}

type UserList struct {
	Items []*User
}

type UserMeta struct {
	ID     string
	Email  string
	Name   string
	Status string
}
type UpdatePasswordReq struct {
	CurrentPassword string
	NewPassword     string
	ConfirmPassword string
}

type UserRepo interface {
	FindUserByEmail(ctx context.Context, email string) (*User, error)
	FindUserByID(ctx context.Context, id string) (*User, error)
	Update(ctx context.Context, user *User) error
	ListAll(ctx context.Context, op ListOption) ([]*User, *Pagination, error)
	Create(ctx context.Context, user *User) (*User, error)
	Delete(ctx context.Context, id string) error
	Exist(ctx context.Context, email string) (bool, *User, error)
}

type UserUsecase struct {
	repo                              UserRepo
	sysUc                             *SysConfigUsecase
	logger                            *slog.Logger
	redis                             *redisutil.DifyRedis
	policy                            *PasswordPolicyUsecase
	passwordMetricsKey                []byte
	jwtKey                            string
	failedEmailPasswordLoginRateLimit int32
}

func NewUserUsecase(repo UserRepo, sysUc *SysConfigUsecase, logger *slog.Logger, c *conf.Server, redis *redisutil.DifyRedis, policy *PasswordPolicyUsecase) *UserUsecase {
	// Decode base64 key string (44 base64 chars = 32 bytes) and hash with SHA-256 for 32-byte key
	base64Key := c.Enterprise.PasswordEncryptionKey
	key, err := base64.StdEncoding.DecodeString(base64Key)
	if err != nil {
		// Log error but don't panic, metrics encryption will fail gracefully
		logger.Error("failed to decode password encryption key from base64", "error", err)
		key = []byte{}
	}
	metricsKey := sha256.Sum256(key)

	return &UserUsecase{
		repo:                              repo,
		sysUc:                             sysUc,
		logger:                            logger,
		jwtKey:                            c.Enterprise.JwtToken,
		redis:                             redis,
		policy:                            policy,
		passwordMetricsKey:                metricsKey[:],
		failedEmailPasswordLoginRateLimit: c.Enterprise.FailedEmailPasswordLoginRateLimit,
	}
}

func (u *UserUsecase) Login(ctx context.Context, req *LoginReq) (*User, error) {
	clientIP, _ := ctx.Value(contextkeys.ClientIPKey).(string)
	if clientIP == "" {
		clientIP = "unknown"
	}
	ctx = context.Background()
	failedLoginRateLimiter := u.redis.NewSlidingWindowRateLimiter(
		getFailedLoginRateLimitKey(req.Email, clientIP),
		int64(u.failedEmailPasswordLoginRateLimit),
		24*time.Hour)

	slot, reserved, err := failedLoginRateLimiter.Reserve(ctx)
	if err != nil {
		return nil, err
	}
	if !reserved {
		return nil, berror.ErrorSysUserRateLimitExceeded
	}

	user, plainPassword, err := u.verifyCredentials(ctx, req)
	if err != nil {
		if !errors.Is(err, berror.ErrorEmailOrPasswordIncorrect) {
			if releaseErr := failedLoginRateLimiter.Release(ctx, slot); releaseErr != nil {
				u.logger.Error("failed to release login rate limiter slot", "email", req.Email, "error", releaseErr)
			}
		}
		return nil, err
	}

	// reset limit
	err = failedLoginRateLimiter.Reset(ctx)
	if err != nil {
		u.logger.Error("failed to reset failed login rate limiter", "email", req.Email, "error", err)
	}

	if user.Status == account.MemberStatusBanned.String() {
		return nil, berror.ErrorUserBanned
	}

	// Check and update password strength cipher and policy compliance
	needUpdate := false

	// Fill missing password_strength_cipher for historical data
	if user.PasswordStrengthCipher == "" {
		metrics := password.ComputeMetrics(plainPassword)
		ciphertext, err := password.EncryptMetrics(metrics, u.passwordMetricsKey)
		if err != nil {
			u.logger.Error("failed to encrypt password metrics", "user_id", user.ID, "error", err)
		} else {
			user.PasswordStrengthCipher = ciphertext
			needUpdate = true
			u.logger.Info("generated password strength cipher", "user_id", user.ID)
		}
	}

	// Update database if needed (for password_strength_cipher)
	if needUpdate {
		if updateErr := u.repo.Update(ctx, user); updateErr != nil {
			u.logger.Error("failed to update user during login", "user_id", user.ID, "error", updateErr.Error())
			// Don't block login on update failure
		}
	}

	return user, nil
}

func (u *UserUsecase) verifyCredentials(ctx context.Context, req *LoginReq) (*User, string, error) {
	plainPassword, err := base64.StdEncoding.DecodeString(req.EncodedPassword)
	if err != nil {
		return nil, "", berror.ErrorEmailOrPasswordIncorrect
	}

	user, err := u.repo.FindUserByEmail(ctx, req.Email)
	if errors.Is(err, berror.ErrorUserEmailNotFound) {
		return nil, "", berror.ErrorEmailOrPasswordIncorrect
	}
	if err != nil {
		return nil, "", err
	}

	err = u.checkPassword(user.Salt, string(plainPassword), user.Password)
	if errors.Is(err, berror.ErrorIncorrectPassword) {
		return nil, "", berror.ErrorEmailOrPasswordIncorrect
	}
	if err != nil {
		return nil, "", err
	}
	return user, string(plainPassword), nil
}

func getFailedLoginRateLimitKey(email, ip string) string {
	return fmt.Sprintf("enterprise:dashboard:failed_email_password_login_rate_limit:%s:%s", email, ip)
}

func getFailedLoginRateLimitKeyPattern(email string) string {
	return fmt.Sprintf("enterprise:dashboard:failed_email_password_login_rate_limit:%s:*", redisutil.EscapeGlobLiteral(email))
}

func (u *UserUsecase) resetFailedLoginLockouts(ctx context.Context, email string) error {
	return u.redis.DeleteKeysByPattern(ctx, getFailedLoginRateLimitKeyPattern(email))
}

// isPasswordLoginEnabled checks if email/password login is enabled in system settings
func (u *UserUsecase) isPasswordLoginEnabled(ctx context.Context) bool {
	setting, err := u.sysUc.GetSystemUserSetting(ctx)
	if err != nil {
		u.logger.Error("failed to get system user settings", "error", err)
		return false
	}
	return setting.EnableEmailPasswordLogin
}

// calculatePasswordExpiry calculates password expiry status
// Returns: expired (whether password has expired), daysLeft (days until expiry, -1 if expiry disabled)
func calculatePasswordExpiry(policy *PasswordPolicy, passwordChangedAt *time.Time) (expired bool, daysLeft int32) {
	if !policy.ExpiryEnabled || passwordChangedAt == nil {
		return false, -1
	}

	expiryTime := passwordChangedAt.Add(time.Duration(policy.ExpiryDays) * 24 * time.Hour)
	now := time.Now().UTC()

	if now.After(expiryTime) {
		return true, 0
	}

	days := max(int32(math.Ceil(time.Until(expiryTime).Hours()/24)), 0)
	return false, days
}

// passwordMeetsPolicy checks if password meets the current policy requirements
func (u *UserUsecase) passwordMeetsPolicy(user *User, policy *PasswordPolicy, plainPassword string) bool {
	if plainPassword != "" {
		return password.Validate(policy.ToPasswordUtilPolicy(), plainPassword) == nil
	}

	if user.PasswordStrengthCipher == "" {
		return false
	}

	metrics, err := password.DecryptMetrics(user.PasswordStrengthCipher, u.passwordMetricsKey)
	if err != nil {
		return false
	}
	return password.MetricsMeetPolicy(metrics, policy.ToPasswordUtilPolicy())
}

// EvaluatePasswordStatus computes whether a user needs to change their password
// and returns the reason and days until expiry.
// If plainPassword is empty, it will use the encrypted metrics from user.PasswordStrengthCipher.
func (u *UserUsecase) EvaluatePasswordStatus(
	ctx context.Context,
	user *User,
	policy *PasswordPolicy,
	plainPassword string,
) (requireChange bool, reason PasswordChangeReason, daysToExpire int32) {
	if !u.isPasswordLoginEnabled(ctx) {
		return false, PasswordChangeReasonUnspecified, -1
	}

	if user.PasswordIsTemporary || user.PasswordStrengthCipher == "" {
		return true, PasswordChangeReasonTemp, -1
	}

	expired, daysToExpire := calculatePasswordExpiry(policy, user.PasswordChangedAt)
	if expired {
		return true, PasswordChangeReasonExpired, 0
	}

	if !u.passwordMeetsPolicy(user, policy, plainPassword) {
		return true, PasswordChangeReasonPolicy, -1
	}

	return false, PasswordChangeReasonUnspecified, daysToExpire
}

func (u *UserUsecase) CurrentUser(ctx context.Context) (*User, error) {
	uid, err := getUserIDFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	user, err := u.repo.FindUserByID(ctx, uid)
	if err != nil {
		return nil, berror.ErrorUserUnauthenticated
	}

	if user.Status == account.MemberStatusBanned.String() {
		return nil, berror.ErrorUserUnauthenticated
	}

	t := time.Now().UTC()
	user.LastActiveAt = &t
	err = u.repo.Update(ctx, user)
	if err != nil {
		return nil, err
	}

	return user, nil
}

func getUserIDFromCtx(ctx context.Context) (string, error) {
	if token, ok := jwtctx.FromContext(ctx); ok {
		switch claim := token.(type) {
		case *jwtv5.MapClaims:
			userID := (*claim)["user_id"]
			return userID.(string), nil
		case *auth.EnterpriseClaims:
			return claim.GetUserID(), nil
		case *auth.DifyClaims:
			return claim.GetUserID(), nil
		}
	}
	return "", berror.ErrorInvalidToken
}

func getDifyUserIDFromCtx(ctx context.Context) (string, error) {
	token, ok := jwtctx.FromContext(ctx)
	if !ok {
		return "", berror.ErrorInvalidToken
	}

	// Only accept DifyClaims (Dify Console API tokens)
	if claim, ok := token.(*auth.DifyClaims); ok {
		return claim.GetUserID(), nil
	}

	return "", berror.ErrorInvalidToken
}

func (u *UserUsecase) UpdatePassword(ctx context.Context, req *UpdatePasswordReq) error {
	user, err := u.CurrentUser(ctx)
	if err != nil {
		return err
	}

	// Verify current password only for non-temporary passwords
	if !user.PasswordIsTemporary && user.PasswordStrengthCipher != "" {
		if req.CurrentPassword == "" {
			return berror.ErrorIncorrectPassword
		}
		err = u.checkPassword(user.Salt, req.CurrentPassword, user.Password)
		if err != nil {
			return err
		}
	}
	// If temporary password, skip current password verification

	if req.NewPassword != req.ConfirmPassword {
		return berror.ErrorPasswordConfirmationMismatch
	}

	same, err := password.VerifyPassword(user.Salt, user.Password, req.NewPassword)
	if err != nil {
		return err
	}
	if same {
		return berror.ErrorPasswordSameAsLast
	}

	policy, err := u.policy.Current(ctx)
	if err != nil {
		return err
	}

	// Build user context for password strength checking
	userCtx := &password.UserContext{
		Email: user.Email,
		Name:  user.Name,
	}

	if err := password.ValidateWithStrength(policy.ToPasswordUtilPolicy(), req.NewPassword, userCtx); err != nil {
		return err
	}

	hashResult, err := password.HashWithPolicy(req.NewPassword, policy.ToPasswordUtilPolicy(), u.passwordMetricsKey)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	user.Password = hashResult.HashBase64
	user.Salt = hashResult.SaltBase64
	user.PasswordChangedAt = &now
	user.PasswordIsTemporary = false
	user.PasswordStrengthCipher = hashResult.Ciphertext

	err = u.repo.Update(ctx, user)
	if err != nil {
		return err
	}
	clientIP, _ := ctx.Value(contextkeys.ClientIPKey).(string)
	if clientIP == "" {
		clientIP = "unknown"
	}
	failedLoginRateLimiter := u.redis.NewSlidingWindowRateLimiter(
		getFailedLoginRateLimitKey(user.Email, clientIP),
		int64(u.failedEmailPasswordLoginRateLimit),
		24*time.Hour)
	err = failedLoginRateLimiter.Reset(ctx)
	if err != nil {
		u.logger.Error("failed to reset failed login rate limiter for user %s: %v", user.Name, err)
	}
	return nil
}

func (u *UserUsecase) checkPassword(salt, passwd, target string) error {
	base64PasswordHashed, err := password.HashPBKDF2(passwd, salt)
	if err != nil {
		return errors.Wrap(err, "failed to hash password")
	}

	if base64PasswordHashed != target {
		return berror.ErrorIncorrectPassword
	}

	return nil
}

func (u *UserUsecase) List(ctx context.Context, op ListOption) (UserList, Pagination, error) {
	us, pagination, err := u.repo.ListAll(ctx, op)
	if err != nil {
		return UserList{}, Pagination{}, err
	}
	return UserList{
		Items: us,
	}, *pagination, nil
}

func (u *UserUsecase) Get(ctx context.Context, id string) (*User, error) {
	us, err := u.repo.FindUserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return us, nil
}

func (u *UserUsecase) Create(ctx context.Context, user UserMeta) (*User, error) {
	ok, _, err := u.repo.Exist(ctx, user.Email)
	if err != nil {
		return nil, berror.ErrorCreateUserFailed
	}
	if ok {
		return nil, berror.ErrorUserExists
	}

	policy, err := u.policy.Current(ctx)
	if err != nil {
		return nil, err
	}
	plain, err := password.GenerateString(policy.ToPasswordUtilPolicy(), policy.MinLength)
	if err != nil {
		return nil, err
	}
	hashResult, err := password.HashWithPolicy(plain, policy.ToPasswordUtilPolicy(), u.passwordMetricsKey)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	newUser, err := u.repo.Create(ctx, &User{
		Email:                  user.Email,
		Name:                   user.Name,
		Status:                 user.Status,
		Salt:                   hashResult.SaltBase64,
		Password:               hashResult.HashBase64,
		PasswordChangedAt:      &now,
		PasswordIsTemporary:    true,
		PasswordStrengthCipher: hashResult.Ciphertext,
	})
	if err != nil {
		return nil, berror.ErrorCreateUserFailed
	}
	return &User{
		ID:        newUser.ID,
		Email:     newUser.Email,
		Status:    newUser.Status,
		CreatedAt: newUser.CreatedAt,
		Password:  plain,
	}, nil
}

func (u *UserUsecase) Update(ctx context.Context, us *User) error {
	account, err := u.repo.FindUserByID(ctx, us.ID)
	if err != nil {
		return err
	}

	account.Name = us.Name
	account.Email = us.Email
	account.Status = us.Status

	err = u.repo.Update(ctx, account)
	if err != nil {
		return err
	}
	return nil
}

func (u *UserUsecase) Delete(ctx context.Context, id string) (*User, error) {
	us, err := u.repo.FindUserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return us, u.repo.Delete(ctx, id)
}

func (u *UserUsecase) ResetUserPassword(ctx context.Context, id string) (string, error) {
	us, err := u.repo.FindUserByID(ctx, id)
	if err != nil {
		return "", err
	}
	policy, err := u.policy.Current(ctx)
	if err != nil {
		return "", err
	}
	plain, err := password.GenerateString(policy.ToPasswordUtilPolicy(), policy.MinLength)
	if err != nil {
		return "", err
	}
	hashResult, err := password.HashWithPolicy(plain, policy.ToPasswordUtilPolicy(), u.passwordMetricsKey)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	us.Password = hashResult.HashBase64
	us.Salt = hashResult.SaltBase64
	us.PasswordChangedAt = &now
	us.PasswordIsTemporary = true
	us.PasswordStrengthCipher = hashResult.Ciphertext
	err = u.repo.Update(ctx, us)
	if err != nil {
		return "", err
	}

	if err := u.resetFailedLoginLockouts(ctx, us.Email); err != nil {
		u.logger.Error("failed to reset failed login rate limiter for user %s: %v", us.Email, err)
	}
	return plain, nil
}

func (u *UserUsecase) CreateUserWithPassword(ctx context.Context, email string, pw string) error {
	ok, _, err := u.repo.Exist(ctx, email)
	if err != nil {
		return berror.ErrorCreateUserFailed
	}
	if ok {
		return berror.ErrorUserExists
	}
	policy, err := u.policy.Current(ctx)
	if err != nil {
		return err
	}

	hashResult, err := password.HashWithPolicy(pw, policy.ToPasswordUtilPolicy(), u.passwordMetricsKey)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	_, err = u.repo.Create(ctx, &User{
		Email:                  email,
		Name:                   "Admin",
		Status:                 "active",
		Salt:                   hashResult.SaltBase64,
		Password:               hashResult.HashBase64,
		PasswordChangedAt:      &now,
		PasswordIsTemporary:    true,
		PasswordStrengthCipher: hashResult.Ciphertext,
	})
	return err
}

type SSOLoginWithEmailResult struct {
	User      *User
	IsUserNew bool
}

func (m *UserUsecase) SSOLoginWithEmail(ctx context.Context, email string, allowRegister bool) (*SSOLoginWithEmailResult, error) {
	var err error
	if email == "" {
		return nil, errors.Wrap(berror.ErrorInvalidArgument, "missing email")
	}
	exist, user, _ := m.repo.Exist(ctx, email)
	if !exist {
		if allowRegister {
			user, err = m.Create(ctx, UserMeta{
				Email:  email,
				Name:   email,
				Status: "active",
			})
			if err != nil {
				return nil, err
			}

		} else {
			return nil, errors.New("account not found")
		}
	}

	if user.Status == account.MemberStatusBanned.String() {
		return nil, errors.New("account is banned")
	}

	return &SSOLoginWithEmailResult{
		User:      user,
		IsUserNew: !exist,
	}, nil
}
