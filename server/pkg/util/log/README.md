# Level-Aware Logging Middleware
日志中间件：默认 DEBUG 级别显示请求参数，INFO+ 级别自动隐藏。

## 使用

```go
// 替换标准 logging 中间件
import logmw "github.com/langgenius/dify-enterprise/pkg/util/log"

http.Middleware(
    logmw.Server(logger),  // 自动根据 LOG_LEVEL 隐藏 args
)
```

## 环境变量控制

```bash
LOG_LEVEL=DEBUG  # 显示 args (开发环境)
LOG_LEVEL=INFO   # 隐藏 args (生产环境)
```

## 配置选项

```go
// 显示占位符而非完全隐藏
logmw.Server(logger, logmw.WithHideArgsPlaceholder("[HIDDEN]"))

// 自定义显示级别阈值
logmw.Server(logger, logmw.WithShowArgsMinLevel(log.LevelWarn))

// 自定义参数处理器（用于脱敏）
processor := logmw.ArgsProcessorFunc(func(req interface{}) string {
    return redact(req)  // 自定义脱敏逻辑
})
logmw.Server(logger, logmw.WithArgsProcessor(processor))
```

## 行为对比

| 级别 | args 字段 | 场景 |
|------|-----------|------|
| DEBUG | `args={id:123 token:secret}` | 开发调试 |
| INFO+ | 省略 args 字段 | 生产环境 |
| INFO+ + placeholder | `args=[HIDDEN]` | 需要占位符 |

## 兼容 Kratos 默认 日志中间件 的脱敏接口

```go
// 自动调用 Redact() 方法
type MyRequest struct {
    Token string
}

func (r MyRequest) Redact() string {
    return "MyRequest{Token:[REDACTED]}"
}
```