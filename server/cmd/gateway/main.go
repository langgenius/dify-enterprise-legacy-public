package main

import (
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/service_api_router"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/webapp_router"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/audit"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/credential_patch"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/deletion_guard"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/logging"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/rbac"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/resource_group"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/trace"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/workflow_deployment_patch"

	caddycmd "github.com/caddyserver/caddy/v2/cmd"
	_ "github.com/caddyserver/caddy/v2/modules/standard"
)

func main() {
	caddycmd.Main()
}
