# Repository Guidelines

本仓库为答题锁屏项目，当前实现 Go + SQLite 后端与内嵌管理页面；Windows 锁屏客户端仍在开发。

## 平台功能一致性（用户长期要求）

- 所有客户端平台必须保持功能和业务规则一致，明确包括 Windows、Android、iOS；新增平台同样适用。任何一端新增功能、修改规则或修复行为时，必须同步检查并落实其余平台及共用后端，不能只完成单端就宣称任务整体完成。
- 统一题库及判题能力、计时与周期恢复、休息、奖励、启停、家长密码、授权和在线更新语义。当前共同规则包括基础5分钟出题、基础使用10分钟后休息30分钟、每题5分钟且最多30分钟的一次性奖励、启用无需密码、停用及敏感设置验证管理密码；奖励分别用于下一次出题和下一次休息，用完后不再沿用。
- 每次客户端进程或系统服务重新启动时默认开启守护，不沿用上次停用；密码或后台停用只对本次运行有效。已启用的周期、答题、休息及奖励仍按原进度恢复，关闭设置窗口不视为进程重启。
- 修改前检查跨平台影响，交付时分别记录三端的实现、构建、实测和部署状态；尚未实现或尚未验证的平台必须列为未完成差异，并在 `docs/implementation-status.md` 跟踪，不能遗漏，也不能把某一端通过描述为三端通过。
- 平台原生机制可以不同，但不能静默改变共同业务规则。系统能力限制应明确说明、记录实际差异及可行的等效方案；不能伪造能力或验收结果。

## 已交付客户端的数据合同

- Windows 0.7.x 已交付的私有 SQLite，以及 Android 0.2.4-dev 已交付的 Keystore 加密状态，包含用户的绑定、密码、授权和当前周期；升级必须保留这些材料和已获得的期限。按用户2026-11-09的新规则，停用不再跨进程重启保留。
- Android 切换到共用引擎时，允许一次性导入0.2.4-dev实际已发布的状态和 PBKDF2 密码摘要；旧密码验证成功后，在新算法长度范围内升级摘要。导入须原子、幂等，成功后删除已废弃的业务状态，不能长期双写或保留两套计时引擎。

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
