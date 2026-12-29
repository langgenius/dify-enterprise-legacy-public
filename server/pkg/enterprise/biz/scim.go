package biz

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/elimity-com/scim"
	serrors "github.com/elimity-com/scim/errors"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

const (
	// User attributes: https://datatracker.ietf.org/doc/html/rfc7643#section-4.1
	userNameAttr    = "userName"
	displayNameAttr = "displayName"
	activeAttr      = "active"

	// Group attributes: https://datatracker.ietf.org/doc/html/rfc7643#section-4.2
	membersAttr = "members"
)

const (
	maxResults = 100
)

// SCIMUsecase handles SCIM operations
type SCIMUsecase struct {
	sysConfigRepo sysconf.SysConfigRepo
	logger        *slog.Logger
}

// NewSCIMUsecase creates a new SCIM usecase
func NewSCIMUsecase(
	sysConfigRepo sysconf.SysConfigRepo,
	logger *slog.Logger,
) *SCIMUsecase {
	return &SCIMUsecase{
		sysConfigRepo: sysConfigRepo,
		logger:        logger,
	}
}

// UnmarshalScimSettings RawValue.Data → ScimSettings
func UnmarshalScimSettings(data []byte) (*sysconf.ScimSettings, error) {
	var cfg sysconf.ScimSettings
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// token related operations
func generateRandomToken(length int) (string, error) {
	b := make([]byte, length)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func generateMaskedToken(secretKey string) string {
	return fmt.Sprintf("%s****%s", secretKey[:4], secretKey[len(secretKey)-4:])
}

// GenerateTokenWithHash generates salt, token, hashedToken, maskedToken, err
func GenerateTokenWithHash() (string, string, string, string, error) {
	token, err := generateRandomToken(32)
	if err != nil {
		return "", "", "", "", err
	}
	salt, err := generateRandomToken(32)
	if err != nil {
		return "", "", "", "", err
	}

	hashedToken := HashToken(token, salt)
	maskedToken := generateMaskedToken(token)

	return salt, token, hashedToken, maskedToken, nil
}

func HashToken(token, salt string) string {
	h := hmac.New(sha256.New, []byte(salt))
	h.Write([]byte(token))
	return hex.EncodeToString(h.Sum(nil))
}

func (u *SCIMUsecase) GetSettings(ctx context.Context) (*sysconf.ScimSettings, error) {
	ret, err := sysconf.GetOrDefault(ctx, u.sysConfigRepo, sysconf.SCIM_SETTINGS)
	if err != nil {
		return nil, err
	}
	return ret, nil
}

func (u *SCIMUsecase) UpdateSettings(ctx context.Context, settings *sysconf.ScimSettings) (*sysconf.ScimSettings, error) {
	err := sysconf.Set(ctx, u.sysConfigRepo, sysconf.SCIM_SETTINGS, &sysconf.ScimSettings{
		Enabled: settings.Enabled,
	})
	if err != nil {
		return nil, err
	}
	return settings, nil
}

// CreateBearerToken creates a new SCIM bearer token
func (u *SCIMUsecase) CreateBearerToken(ctx context.Context) (string, error) {
	salt, token, hashedToken, maskedToken, err := GenerateTokenWithHash()
	if err != nil {
		return "", err
	}
	err = sysconf.Set(ctx, u.sysConfigRepo, sysconf.SCIM_BEARER_TOKEN, &map[string]string{
		"salt": salt,
		"hash": hashedToken,
		"mask": maskedToken,
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// GetBearerToken retrieves the current SCIM bearer token (masked for security)
func (u *SCIMUsecase) GetBearerToken(ctx context.Context) (string, error) {
	settings, err := sysconf.Get(ctx, u.sysConfigRepo, sysconf.SCIM_BEARER_TOKEN)
	if data.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if hash, ok := (*settings)["mask"]; ok && len(hash) > 8 {
		return fmt.Sprintf("%s****%s", hash[:4], hash[len(hash)-4:]), nil
	}
	return "", errors.ErrorSCIMTokenNotFound
}

// DeleteBearerToken deletes the current SCIM bearer token
func (u *SCIMUsecase) DeleteBearerToken(ctx context.Context) error {
	return sysconf.Delete(ctx, u.sysConfigRepo, sysconf.SCIM_BEARER_TOKEN)
}

func (u *SCIMUsecase) GetLastSyncAt(ctx context.Context) (time.Time, error) {
	ret, err := sysconf.GetOrDefault(ctx, u.sysConfigRepo, sysconf.SCIM_LAST_SYNC_AT)
	if err != nil {
		return time.Time{}, err
	}
	return *ret, nil
}

func (u *SCIMUsecase) UpdateLastSyncAt(ctx context.Context, syncTime time.Time) error {
	return sysconf.Set(ctx, u.sysConfigRepo, sysconf.SCIM_LAST_SYNC_AT, &syncTime)
}

// IsScimEnabled checks if SCIM is enabled by reading from database
func (u *SCIMUsecase) IsScimEnabled(ctx context.Context) (bool, error) {
	settings, err := u.GetSettings(ctx)
	if err != nil {
		return false, err
	}
	return settings.Enabled, nil
}

// VerifyScimToken verifies the provided SCIM token by reading from database
func (u *SCIMUsecase) VerifyScimToken(ctx context.Context, providedToken string) (bool, error) {
	tokenData, err := sysconf.GetOrDefault(ctx, u.sysConfigRepo, sysconf.SCIM_BEARER_TOKEN)
	if err != nil {
		return false, err
	}
	salt, ok1 := (*tokenData)["salt"]
	hash, ok2 := (*tokenData)["hash"]
	if !ok1 || !ok2 || salt == "" || hash == "" {
		return false, nil
	}

	providedHash := HashToken(providedToken, salt)
	return providedHash == hash, nil
}

func getRequiredResource[T string | bool](attributes scim.ResourceAttributes, key string) (T, error) {
	var val T
	valIntf, ok := attributes[key]
	if !ok || valIntf == nil {
		return val, serrors.ScimErrorBadParams([]string{key})
	}
	val, ok = valIntf.(T)
	if !ok {
		return val, serrors.ScimErrorBadParams([]string{key})
	}
	return val, nil
}

func getOptionalResource[T string | bool](attributes scim.ResourceAttributes, key string) (*T, error) {
	var valPtr *T
	valIntf, ok := attributes[key]
	if ok && valIntf != nil {
		val, ok := valIntf.(T)
		if !ok {
			return nil, serrors.ScimErrorBadParams([]string{key})
		}
		valPtr = &val
	}
	return valPtr, nil
}

// normalizeEmail
// Both the local-part and domain of a mailbox are treated as case insensitive.
// This differs from RFC5321 for compatibility reasons with most email systems.
// https://datatracker.ietf.org/doc/html/rfc5321#section-2.4
func normalizeEmail(email string) (string, error) {
	email = removeWhitespace(email)
	emailParts := strings.SplitN(email, "@", 2)
	if len(emailParts) != 2 {
		return "", fmt.Errorf("invalid email %s", email)
	}
	emailParts[0] = strings.ToLower(emailParts[0])
	emailParts[1] = strings.ToLower(emailParts[1])
	return strings.Join(emailParts, "@"), nil
}

func removeWhitespace(str string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, str)
}

func getComplexResourceSlice(attributes scim.ResourceAttributes, key string) ([]map[string]any, error) {
	valIntf, ok := attributes[key]
	if ok && valIntf != nil {
		valSliceIntf, ok := valIntf.([]any)
		if !ok {
			return nil, serrors.ScimErrorBadParams([]string{key})
		}
		val := make([]map[string]any, 0, len(valSliceIntf))
		for _, v := range valSliceIntf {
			valMap, ok := v.(map[string]any)
			if !ok {
				return nil, serrors.ScimErrorBadParams([]string{key})
			}
			if len(valMap) > 0 {
				val = append(val, valMap)
			}
		}
		return val, nil
	}
	return nil, nil
}
