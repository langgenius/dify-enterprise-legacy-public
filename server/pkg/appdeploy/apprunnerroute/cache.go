package apprunnerroute

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/google/uuid"
)

const (
	APITokenPrefix              = "app-"
	APITokenRouteCacheKeyPrefix = "apitoken:route:"
	APITokenRouteServicePort    = int32(5001)
)

func RouteCacheKey(hashedToken string) string {
	return APITokenRouteCacheKeyPrefix + hashedToken
}

func RouteDigest(secret, token string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(token))
	return hex.EncodeToString(mac.Sum(nil))
}

func BuildAppRunnerServiceName(envID uuid.UUID) string {
	return "apprunner-" + strings.ReplaceAll(envID.String(), "-", "")
}

func BuildIsolatedAppRunnerName(environmentID, deploymentID uuid.UUID) string {
	sum := sha256.Sum256([]byte(environmentID.String() + ":" + deploymentID.String()))
	envHex := strings.ReplaceAll(environmentID.String(), "-", "")
	deploymentHex := strings.ReplaceAll(deploymentID.String(), "-", "")
	return "apprunner-" + envHex[:8] + "-" + deploymentHex[:8] + "-" + hex.EncodeToString(sum[:])[:8]
}
