# Dify Daemon Client

用于与 `dify-plugin-daemon` 服务通信的 Go 客户端库。


## 快速开始

### 基本使用

```go
import "github.com/langgenius/dify-enterprise/pkg/daemonclient"

// 创建客户端
config := &daemonclient.Config{
    Endpoint:   "http://localhost:5002",
    ServerKey:  "your-server-key",
    Timeout:    30 * time.Second,
    RetryCount: 3,
}

client, err := daemonclient.NewDaemonClientset(config)
if err != nil {
    log.Fatal(err)
}
defer client.Close()

ctx := context.Background()
tenantID := "your-tenant-id"
```

### 使用默认配置

```go
// 使用默认配置 (http://localhost:5002)
config := daemonclient.DefaultConfig()
config.ServerKey = "your-server-key"

client, err := daemonclient.NewDaemonClientset(config)
if err != nil {
    log.Fatal(err)
}
```

## API 使用

### 插件管理

```go
// 列出插件
plugins, err := client.Plugins().ListPlugins(ctx, tenantID, 1, 100)

// 获取插件清单
manifest, err := client.Plugins().GetPluginManifest(ctx, tenantID, pluginID)

// 获取插件图标
iconData, mimetype, err := client.Plugins().GetPluginIcon(ctx, tenantID, pluginID)
```

### 工具提供者

```go
// 获取工具提供者列表
providers, err := client.Tools().FetchToolProviders(ctx, tenantID)

// 获取具体提供者信息
provider, err := client.Tools().GetToolProvider(ctx, tenantID, "openai", pluginID)

// 获取凭据架构
schema, err := client.Tools().GetApiKeyCredentialsSchema(ctx, tenantID, "openai")

// 验证凭据
isValid, err := client.Tools().ValidateToolProviderCredentials(ctx, tenantID, userID, "openai", credentials)
```

### 模型提供者

```go
// 获取模型提供者列表
providers, err := client.Models().FetchModelProviders(ctx, tenantID)

// 获取模型架构
schema, err := client.Models().GetModelSchema(ctx, tenantID, userID, pluginID, "openai", "llm", "gpt-4", credentials)

// 验证模型凭据
isValid, err := client.Models().ValidateModelCredentials(ctx, tenantID, userID, pluginID, "openai", "llm", "gpt-4", credentials)

// 验证提供者凭据
isValid, err := client.Models().ValidateModelProviderCredentials(ctx, tenantID, userID, pluginID, "openai", credentials)
```

## 错误处理

使用 Kratos v2 错误处理：

```go
import "github.com/langgenius/dify-enterprise/pkg/daemonclient/errors"

_, err := client.Tools().FetchToolProviders(ctx, tenantID)
if err != nil {
    if errors.IsNotFound(err) {
        log.Println("Resource not found")
    } else if errors.IsUnauthorized(err) {
        log.Println("Authentication failed")
    } else if errors.IsInternalError(err) {
        log.Println("Internal server error")
    } else {
        log.Printf("Other error: %v", err)
    }
}
```

## 配置选项

### 完整配置示例

```go
config := &daemonclient.Config{
    Endpoint:   "http://localhost:5002",
    ServerKey:  "your-server-key-here",
    Timeout:    30 * time.Second,
    RetryCount: 3,
}
```

### 配置参数说明

| 参数 | 类型 | 默认值                     | 说明 |
|------|------|-------------------------|------|
| `Endpoint` | `string` | `http://localhost:5002` | Daemon 服务端点 |
| `ServerKey` | `string` | -                       | 服务器认证密钥（必填） |
| `Timeout` | `time.Duration` | `5s`                    | 请求超时时间 |
| `RetryCount` | `int` | `3`                     | 重试次数 |

## 测试

```bash
cd dify-enterprise/pkg/daemonclient
go test -v .
```
