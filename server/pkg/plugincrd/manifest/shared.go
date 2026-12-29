package manifest

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/plugincrd/shader"
)

const (
	DifyPluginContainerName       = "dify-plugin"
	CmMountPath                   = "/app/plugin-conf"
	TempDir                       = "/tmp"
	ServicePort             int32 = 8080
)

var (
	DefaultIngressClass string = "nginx"
	NginxPort           int32  = getNginxPort()
)

// getNginxPort retrieves the nginx port from environment variable NGINX_PORT,
// defaulting to 80 if not set or invalid
func getNginxPort() int32 {
	portStr := os.Getenv("NGINX_PORT")
	if portStr == "" {
		return 80
	}

	port, err := strconv.ParseInt(portStr, 10, 32)
	if err != nil {
		// If parsing fails, return default port 80
		return 80
	}

	// Validate port range
	if port < 1 || port > 65535 {
		return 80
	}

	return int32(port)
}

func SvcName(plgName string) string {
	return fmt.Sprintf("svc-%s", plgName)
}

func IngressName(plgName string) string {
	return fmt.Sprintf("ingress-%s", plgName)
}

func GetLambdaEndpoint(svcName string) shader.LambdaResp {
	var res shader.LambdaResp
	apiURL := fmt.Sprintf("http://%s:8080/api/result", svcName)
	client := &http.Client{
		Timeout: 5 * time.Second,
	}

	resp, err := client.Get(apiURL)
	if err != nil {
		slog.Error("failed to get lambda endpoint", "error", err)
		return res
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return res
	}

	body, _ := io.ReadAll(resp.Body)
	err = json.Unmarshal(body, &res)
	if err != nil {
		slog.Error("failed to unmarshal lambda response", "error", err)
		return res
	}
	return res
}

func BuilderCmName(name string) string {
	return fmt.Sprintf("builder-config-%s", name)
}

func RunnerCmName(name string) string {
	return fmt.Sprintf("runner-config-%s", name)
}
