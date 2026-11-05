# Repository Guidelines

本仓库为答题锁屏项目，当前实现 Go + SQLite 后端与内嵌管理页面；Windows 锁屏客户端仍在开发。

## 项目结构与模块组织

- `server/cmd/quizlock-server/`：服务、离线导入及手动采集入口。
- `server/internal/`：按 `config`、`storage`、`collector`、`importer`、`questions`、`web` 等职责分包；测试与实现放在同一包。
- `server/internal/web/templates/` 与 `server/internal/web/static/`：内嵌 HTML 和 CSS，修改后需重新构建。
- `data/question-bank/`：题库批次和回归数据；`scripts/`：发布、数据处理和浏览器验证；`docs/`：方案、进度与验收记录。
- `runtime/` 保存私有运行数据，`output/` 保存构建和验证产物，两者均不提交。

## 构建、测试与本地开发

使用 Go 1.27.3 或更新的受支持版本，工具链位置见 `docs/build-environment.md`。在 `server/` 中执行：

```powershell
go test ./...
go vet ./...
go run ./cmd/quizlock-server --config config.example.json --data-dir ../runtime/server --import-enabled=false
```

前两条分别运行测试和静态检查；最后一条启动本地服务并关闭自动采集。访问 `http://127.0.0.1:8765` 创建首个账号。

在仓库根目录执行以下命令，构建 Windows/Linux amd64 运行包到 `output/server/`：

```powershell
powershell -NoProfile -File scripts/publish-server.ps1 -Version 0.3.0-dev
```

## 编码风格与命名

Go 使用 `gofmt` 和 Tab 缩进，包名小写，导出标识符使用 `PascalCase`，内部标识符使用 `camelCase`；Python 使用四空格缩进。遵循 `.gitattributes`：普通文本使用 LF，PowerShell 使用 CRLF。新增或修改的源码注释使用中文，需要署名时沿用 `Author: Shi Chunxiang`。优先复用现有依赖，保持模块职责清晰。

## 测试约定

使用 Go 标准库 `testing` 与 `net/http/httptest`；文件命名为 `*_test.go`，测试函数命名为 `TestXxx`。使用 `t.TempDir()` 隔离数据库和凭据，采集测试使用模拟服务，避免消耗真实额度。当前未设固定覆盖率门槛；行为变更应覆盖相关正常与失败路径。

页面变更可在发布构建后，从仓库根目录执行 `python scripts/smoke-web.py`；需要 Python Playwright 和 Microsoft Edge，截图与日志写入 `output/smoke-web/`。

## 提交与合并请求

现有提交使用简短中文摘要，功能提交常用 `feat:`，例如 `feat: 实现题库导入去重与课程审核管理`。每次提交聚焦单一变更。合并请求说明问题、行为变化和实际验证结果，有关联 issue 时附链接；页面变更附相关截图，并说明配置或数据格式影响。

## 安全与配置

本地配置使用已忽略的 `server/config.local.json`；不要提交运行数据库、账号、会话密钥或日志。`server/tizhuang-api-key.txt` 是已明确授权随源码分发的免费 Key，勿将内容复制到页面或日志。跨机监听必须配置 TLS，首次账号设置仅限本机。锁屏测试应在专用测试环境执行，勿在日常桌面启动锁定测试。
