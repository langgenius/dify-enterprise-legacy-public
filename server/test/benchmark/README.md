# Dify enterprise benchmark

默认使用仓库内的 `config/default.json`：

```bash
cd test/benchmark
k6 run -e CONFIG=config/default.json scenarios/smoke.js --summary-mode=full
```

如需临时切换到其他配置文件，可以覆盖 `CONFIG`：

```bash
cd test/benchmark
k6 run -e CONFIG=/path/to/local-benchmark-config.json scenarios/smoke.js --summary-mode=full
```
