package resourcegroup

import (
	"net/http"
	"path"
	"regexp"
	"strings"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
)

var consoleAppRunPattern = regexp.MustCompile(`^/console/api/apps/([0-9a-fA-F-]+)/(.+)$`)

type RequestResolution = enforcement.RequestResolution

// ExtractIdentity maps Dify app-facing routes to the raw identity needed by the
// existing app resolver.
func ExtractIdentity(r *http.Request) (enforcement.ExtractedIdentity, bool) {
	if r.Method != http.MethodPost {
		return enforcement.ExtractedIdentity{}, false
	}
	requestPath := path.Clean(r.URL.Path)

	if appID, ok := consoleAppIDFromPath(requestPath); ok {
		return enforcement.ExtractedIdentity{Type: v1.IdentityType_IDENTITY_TYPE_APP_ID, Value: appID}, true
	}
	if isServiceExecutionPath(requestPath) {
		if token := bearerToken(r.Header.Get("Authorization")); token != "" {
			return enforcement.ExtractedIdentity{Type: v1.IdentityType_IDENTITY_TYPE_TOKEN, Value: token}, true
		}
		return enforcement.ExtractedIdentity{}, false
	}
	if isWebExecutionPath(requestPath) {
		if appCode := strings.TrimSpace(r.Header.Get("X-App-Code")); appCode != "" {
			return enforcement.ExtractedIdentity{Type: v1.IdentityType_IDENTITY_TYPE_APP_CODE, Value: appCode}, true
		}
	}

	return enforcement.ExtractedIdentity{}, false
}

func isServiceExecutionPath(requestPath string) bool {
	switch requestPath {
	case "/v1/completion-messages", "/v1/chat-messages", "/v1/workflows/run", "/v1/audio-to-text", "/v1/text-to-audio":
		return true
	}
	if strings.HasPrefix(requestPath, "/v1/workflows/tasks/") {
		return true
	}

	const workflowPrefix = "/v1/workflows/"
	if strings.HasPrefix(requestPath, workflowPrefix) && strings.HasSuffix(requestPath, "/run") {
		workflowID := strings.TrimSuffix(strings.TrimPrefix(requestPath, workflowPrefix), "/run")
		return workflowID != "" && !strings.Contains(workflowID, "/")
	}

	return false
}

func isWebExecutionPath(requestPath string) bool {
	switch requestPath {
	case "/api/completion-messages", "/api/chat-messages", "/api/workflows/run", "/api/audio-to-text", "/api/text-to-audio":
		return true
	}
	return strings.HasPrefix(requestPath, "/api/workflows/tasks/")
}

func consoleAppIDFromPath(path string) (string, bool) {
	matches := consoleAppRunPattern.FindStringSubmatch(path)
	if len(matches) != 3 {
		return "", false
	}
	if !isConsoleExecutionSuffix(matches[2]) {
		return "", false
	}
	return strings.TrimSpace(matches[1]), true
}

func isConsoleExecutionSuffix(remaining string) bool {
	switch remaining {
	case "completion-messages", "chat-messages", "workflows/draft/run", "advanced-chat/workflows/draft/run", "audio-to-text", "text-to-audio":
		return true
	}
	return strings.HasPrefix(remaining, "workflow-runs/tasks/") || strings.HasPrefix(remaining, "workflows/draft/nodes/")
}

func bearerToken(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	scheme, token, ok := strings.Cut(value, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	token = strings.TrimSpace(token)
	return token
}
