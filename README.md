# 答题锁屏

Go + SQLite 后端、Windows 与 Android 本地答题客户端。后端使用内嵌页面，部署不需要 Go、Python、Node.js 或独立数据库服务。

## 当前状态

已实现首次本机创建家长账号、登录退出、CSRF 校验、私有 SQLite 与内嵌页面，以及真实题库离线导入、来源／内容去重、课程目录核准、小题编辑发布撤回、可用池与储备容量。每天北京时间 06:00 的题源采集已接入，包含免费额度核对、断点续跑、完整响应归档、去重与储备入库。

多设备后台、可选选题范围、四类判题、错题统计和即时／定时提醒已实现。Windows 离线客户端已接入 SEB 服务和本地引擎，默认300秒、全题库，首次安装内置8道已核对基础题，联网自动增量更新并补报作答。后台每五秒更新连接、阶段、题库和待补报状态。具体进度见 [实施状态](docs/implementation-status.md)。

## Windows 离线客户端

开发安装包为 `output/client/quizlock-windows-x64-0.7.3-dev.zip`。桌面“答题锁屏”或托盘双击可打开控制面板，无需密码启动定时锁屏，停用及敏感设置仍需管理密码。后台支持生成1个月、半年、1年和永久的机器绑定长码，客户端从托盘离线粘贴激活。未授权或到期后只锁屏、不出题，管理密码和后台无条件解锁保持可用。配置签发服务器见[授权部署说明](docs/licensing-setup.md)。

已构建的 Windows x64 安装包随仓库分卷提供，拉取后无需自行编译；合并方法、SHA-256 和构建记录见 [0.7.0-dev 安装包](releases/windows/0.7.0-dev/README.md)。

托盘可用管理密码设置锁屏间隔、年级、科目、上下册、单课或课程范围，默认300秒和全库；本机设置优先于后台，下一周期生效。窗口支持用旧密码修改管理密码；遗忘时由Windows管理员运行配置脚本重置。在线校时复用心跳serverTime，离线保存偏移，不修改系统时钟。

后台“客户端版本”可上传并发布新安装包；托盘“版本更新”输入管理密码后下载，答题桌面恢复后安装，失败尝试回滚并保留本机数据。详见[版本更新说明](docs/client-updates.md)。

详见[离线客户端使用说明](docs/offline-client.md)及[源码构建说明](client/README.md)。当前已通过编译、模拟时钟、原生配置映射和浏览器闭环；真实桌面隔离、中文输入、多屏、安装卸载及 Home／Pro 恢复仍待专用环境验收，不在日常桌面执行锁屏测试。

## Android 客户端

Android 0.3.x 使用原生 Kotlin 和与 Windows 相同的 Go 本地业务引擎，支持离线四类判题、错题与补报、5分钟基础出题、使用10分钟后休息30分钟、仅作用下一次的一次性奖励、本机授权及范围设置。启用无需密码，敏感设置及停用验密；Home 不解除当前限制。

运行 `python3 scripts/publish-android.py --go /path/to/go` 构建 `output/android/quizlock-android-0.3.2-dev-debug.apk`，需要固定 Go Mobile 与 Android NDK。安装、已交付版本状态导入及真机范围见 [Android 客户端](docs/android-client.md)。

内置更新使用后台签名 APK、管理密码确认和系统安装流程，保留已有数据；发布说明见 [Android 在线更新](docs/android-updates.md)。iOS 客户端仍待实现，三端对齐状态分别记录。

## 从源码运行

构建使用 Go 1.27.3 或更新的受支持版本。

```powershell
cd server
go test ./...
go run ./cmd/quizlock-server --config config.example.json --data-dir ../runtime/server --import-enabled=false
```

浏览器打开 <http://127.0.0.1:8765>，首次在本机创建账号。没有默认密码。配置文件中的相对路径按配置文件所在目录解析，命令行路径按启动时目录解析，最终转换为绝对路径。

在“设备管理”中生成十分钟有效的一次性登记凭据，再通过客户端管理员配置脚本连接后台。离线安装配置密码后默认启用；密码或后台停用只对本次运行有效，客户端进程或系统服务重新启动后自动开启守护。已启用的周期及奖励保留，手动重新启用仍需确认密码就绪；授权出题范围至少需要两题，未授权则只锁屏。可按年级、科目、教材、册次、题型及单课／课程闭区间预览和保存，多组范围取并集，普通策略下一周期生效。“提醒”按设备分别记录下发与实际展示，发送后五分钟过期。

“错题统计”展示累计作答、答错次数、错误率及待巩固题目，支持全部设备汇总或按设备筛选。每台设备独立强化错题：普通题抽取权重为 1，每答错一次加 2、最高 9，每答对一次减 2、最低回到 1。只对该设备允许范围内的小题加权，答错后仍先换其他题。统计从本功能启用后的有效判题开始，重试不会重复计数；历史错题在权重回落或题目撤回后保留展示。

设备 API 与 Windows 本机通信约定见 [OpenAPI](docs/contracts/device-api.openapi.yaml) 和 [IPC 契约](docs/contracts/windows-ipc.md)。网页显示通过不授予恢复权限；Windows 服务通过私有本机通道核对本轮真实判题授权。标准答案只保存在服务与受保护客户端引擎中，不进入网页投影。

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
powershell -NoProfile -File scripts/publish-server.ps1 -Version 0.7.0-dev
```

产物位于 `output/server/windows-amd64/quizlock-server.exe` 与 `output/server/linux-amd64/quizlock-server`，这些构建文件不提交到源码仓库。页面和静态资源内嵌于程序，程序可在其他工作目录启动。

开发环境安装 Python Playwright 与 Microsoft Edge 后，可从仓库根目录运行 `python scripts/smoke-web.py` 验证原管理页面，运行 `python scripts/smoke-devices.py` 验证设备、四类答题、公式、提醒和错题统计。两者使用独立临时数据库；测试夹具不会写入正式题库。截图和日志位于忽略的 `output/` 中，部署后端不需要这些开发依赖。

`python scripts/smoke-offline.py` 使用临时本地引擎和服务端验证断网答题、自动重连、补报及在线／离线状态，不启动 SEB 或安装系统服务。

跨机监听必须配置 `--tls-cert` 和 `--tls-key`；本机调试默认监听回环地址。首次账号设置只允许从本机回环地址访问。账号、设备凭据、会话密钥、运行数据库和日志保存在私有数据目录；Web 静态目录不公开这些文件。

## 方案与数据

- [详细实施计划](docs/superpowers/plans/2026-11-03-windows-v1-implementation-plan.md)
- [技术方案与题库基线](docs/superpowers/plans/2026-11-03-windows-v1-design-and-roadmap.md)
- [离线客户端增补计划](docs/superpowers/plans/2026-11-04-offline-client.md)
- 首批数据在 `data/question-bank/2026-11-04-batch01`：200 个真实来源 ID，已确认一组不同 ID 的同题，按已核对规则为 199 组题面；全部保持草稿，不能直接当作已审核课程题库。
- 题源免费 Key 按用户明确要求明文保存在 `server/tizhuang-api-key.txt`，随源码提交；后端发布脚本将该文件复制到两个运行包中。程序默认读取可执行文件同级的 `tizhuang-api-key.txt`，也可通过配置或 `--tizhuang-key-file` 指定路径。Key 不嵌入 Web 静态资源，不输出到日志。

## Windows 验证

固定 SEB `v3.10.3`，发布脚本从固定提交创建独立副本并应用本地接入，不修改上游依赖目录。Service、Browser、Client、Runtime、会话助手和原生测试均已编译；SYSTEM 身份及真实 SEB 配置映射已验证。Runtime 仍提示未包含可选完整性模块。编译与模拟结果不替代真实桌面验收，具体结果见[离线客户端验证](docs/validation/M5-offline-client.md)。
