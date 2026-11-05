# 答题锁屏

Go + SQLite 后端与 Windows 答题锁屏客户端。后端使用内嵌页面，部署不需要 Go、Python、Node.js 或独立数据库服务。

## 当前状态

已实现首次本机创建家长账号、登录退出、CSRF 校验、私有 SQLite 与内嵌页面，以及真实题库离线导入、来源／内容去重、课程目录核准、小题编辑发布撤回、可用池与储备容量。每天北京时间 06:00 的题源采集已接入，包含免费额度核对、断点续跑、完整响应归档、去重与储备入库。

多设备后台、可选选题范围、四类判题、内嵌答题页和即时／定时提醒已实现，并用两台模拟设备完成联调。Windows 锁屏客户端尚未接入；后台操作不能替代真实 Windows 服务的执行。具体进度见 [实施状态](docs/implementation-status.md)。

## 从源码运行

构建使用 Go 1.27.3 或更新的受支持版本。

```powershell
cd server
go test ./...
go run ./cmd/quizlock-server --config config.example.json --data-dir ../runtime/server --import-enabled=false
```

浏览器打开 <http://127.0.0.1:8765>，首次在本机创建账号。没有默认密码。配置文件中的相对路径按配置文件所在目录解析，命令行路径按启动时目录解析，最终转换为绝对路径。

在“设备管理”中生成十分钟有效的一次性登记凭据。新设备默认持续停用；设备端确认本地管理密码已配置，且选题范围至少有两道已审核发布的小题后，才允许明确启用。可按年级、科目、教材、册次、题型及单课／课程闭区间预览和保存，多组范围取并集，普通策略在下一周期生效。“提醒”按设备分别记录下发与实际展示，发送后五分钟过期，持续停用时仍可接收。

设备 API 与后续 Windows 本机通信约定见 [OpenAPI](docs/contracts/device-api.openapi.yaml) 和 [IPC 契约](docs/contracts/windows-ipc.md)。网页显示通过不授予解锁权限；Windows 服务必须使用独立设备凭据核对本轮状态。

服务停止时，可先导入已有批次，再启动同一数据目录：

```powershell
cd server
go run ./cmd/quizlock-server import-batch --batch ../data/question-bank/2026-11-04-batch01 --data-dir ../runtime/server
```

导入不会自动发布题目；先在课程覆盖页核准实际目录，再整理与审核小题。当前源题中存在旧题、合题和未知册次，不能直接认为已覆盖深圳新版教材。

正式启用每日采集时，移除 `--import-enabled=false`。后台“每日采集”页面可以调整北京时间、科目、启停及查看每日额度与请求明细。默认二至六年级语数共 20 个分册各 10 条；先补核准课程基础，再填可用池，满额仍采集储备。成功响应保存在数据目录的 `collection/responses`，应与数据库一同备份。部署机器需要持续运行后端，关机时不能采集。

服务停止时，也可主动检查并续跑当前免费额度：

```powershell
cd server
go run ./cmd/quizlock-server collect-now --config config.example.json --data-dir ../runtime/server
```

人工续跑仍遵守采集启停和退避时间；额度按题源返回日期记账。当日已有其他调用消耗时只补剩余额度；成员限额、无可用来源或故障会显示未完成原因。每天获取量包含重复题，实际新增量可能少于 200。

## 发布后端

```powershell
powershell -NoProfile -File scripts/publish-server.ps1 -Version 0.4.0-dev
```

产物位于 `output/server/windows-amd64/quizlock-server.exe` 与 `output/server/linux-amd64/quizlock-server`，这些构建文件不提交到源码仓库。页面和静态资源内嵌于程序，程序可在其他工作目录启动。

开发环境安装 Python Playwright 与 Microsoft Edge 后，可从仓库根目录运行 `python scripts/smoke-web.py` 验证原管理页面，运行 `python scripts/smoke-devices.py` 验证设备、四类答题、公式及提醒。两者使用独立临时数据库；测试夹具不会写入正式题库。截图和日志位于忽略的 `output/` 中，部署后端不需要这些开发依赖。

跨机监听必须配置 `--tls-cert` 和 `--tls-key`；本机调试默认监听回环地址。首次账号设置只允许从本机回环地址访问。账号、设备凭据、会话密钥、运行数据库和日志保存在私有数据目录；Web 静态目录不公开这些文件。

## 方案与数据

- [详细实施计划](docs/superpowers/plans/2026-11-03-windows-v1-implementation-plan.md)
- [技术方案与题库基线](docs/superpowers/plans/2026-11-03-windows-v1-design-and-roadmap.md)
- 首批数据在 `data/question-bank/2026-11-04-batch01`：200 个真实来源 ID，已确认一组不同 ID 的同题，按已核对规则为 199 组题面；全部保持草稿，不能直接当作已审核课程题库。
- 题源免费 Key 按用户明确要求明文保存在 `server/tizhuang-api-key.txt`，随源码提交；后端发布脚本将该文件复制到两个运行包中。程序默认读取可执行文件同级的 `tizhuang-api-key.txt`，也可通过配置或 `--tizhuang-key-file` 指定路径。Key 不嵌入 Web 静态资源，不输出到日志。

## Windows 验证

固定 SEB `v3.10.3`，已用本地 .NET Framework 4.8 引用程序集构建上游 Service、Runtime 与 Client。Runtime 构建提示未包含可选完整性模块；业务扩展、自有完整性验证、中文输入、桌面隔离和恢复仍待完成。用户确认暂时没有 Windows 测试虚拟机，继续代码实现，不在日常桌面执行锁定测试。
