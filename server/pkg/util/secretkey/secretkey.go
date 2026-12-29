package secretkey

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/wire"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/util/random"
)

var ProviderSet = wire.NewSet(NewSecretKeyManager)

type SecretKeyManager struct {
	salt string
}

func NewSecretKeyManager(conf *conf.Server) *SecretKeyManager {
	return &SecretKeyManager{
		salt: conf.Enterprise.EnterpriseSecretKeySalt,
	}
}

func (m *SecretKeyManager) generateRandomString(length int) (string, error) {
	bytes := make([]byte, length/2)
	_, err := rand.Read(bytes)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

func (m *SecretKeyManager) GenerateRandomNumberString(length int) string {
	res := make([]string, length)
	for i := range length {
		res[i] = strconv.Itoa(random.Random(0, 9))
	}
	// concatenate all numbers into a string
	return strings.Join(res, "")
}

func (m *SecretKeyManager) generateMaskedSecretKey(secretKey string) string {
	return fmt.Sprintf("%s****%s", secretKey[:4], secretKey[len(secretKey)-4:])
}

func (m *SecretKeyManager) GenerateSecretKeyWithHash() (string, string, string, error) {
	secretKey, err := m.generateRandomString(32)
	if err != nil {
		return "", "", "", err
	}

	maskedSecretKey := m.generateMaskedSecretKey(secretKey)
	hashedSecretKey := m.HashSecretKey(secretKey)

	return secretKey, hashedSecretKey, maskedSecretKey, nil
}

func (m *SecretKeyManager) HashSecretKey(secretKey string) string {
	h := hmac.New(sha256.New, []byte(m.salt))
	h.Write([]byte(secretKey))
	return hex.EncodeToString(h.Sum(nil))
}

func MaskSecretKey(secretKey string) string {
	if len(secretKey) == 0 {
		return ""
	}
	if len(secretKey) < 6 {
		return strings.Repeat("*", len(secretKey))
	}
	if len(secretKey) < 10 {
		return fmt.Sprintf("%s****%s", secretKey[:2], secretKey[len(secretKey)-2:])
	}
	return fmt.Sprintf("%s****%s", secretKey[:4], secretKey[len(secretKey)-4:])
}
