# 下次继续入口

记录日期：2026-11-04。用户要求本轮先保存进度，下次继续。当前只做 Windows 第一版，Android、iOS、电视及 HDMI 切源仍搁置。

## 当前代码与提交

- 工程根目录：`C:\work\lock`。
- 远程：`https://gitee.com/shi_chunxiang/lock.git`，分支 `main`。
- 后端基础提交 `4f0fd8c`，用户授权明文 Key 提交 `e051b32`，题库审核提交 `401cdb5`，每日采集功能提交 `f5c3e8e`，均已推送。
- 本记录所在提交仅补充进度文档；恢复时用 `git log -3 --oneline` 查看最新文档提交，用 `git status --short` 保护已有改动。
- 用户明确授权免费题源 Key 明文随工程提交，文件 `C:\work\lock\server\tizhuang-api-key.txt`；已经提交并随后端包复制，无需重新索取、加密或移出 Git，也不在聊天、日志和页面重复输出内容。

## 已完成到哪里

M0 的 Go 与 SEB 构建已验证；Windows 桌面行为待测试环境。M1 后端基础、M2 题库管理及 M3 每日采集工程功能完成。详细证据见 `docs/validation` 中对应阶段文件。

- Go、SQLite、内嵌管理页，首次仅本机设置家长账号、登录和 CSRF；非回环监听必须使用 TLS。
- 首批真实 200 个来源身份对应 199 组题面，重复导入幂等、内容去重、答案冲突隔离、规范小题编辑、课程核准、发布撤回和容量管理。
- 课程容量默认基础 10、单课 50、每科每册 1500；来源储备不受可用池容量限制。
- 每日默认北京时间 06:00，用完题源当天剩余免费 200 条额度；二至六年级语数 20 个分册基础预算各 10，按课程缺口优先、满额继续采集储备。
- 来源请求意图、完整成功响应归档、原子入库／游标／统计、重放、防重入、成员额度限制、未知页隔离与退避续跑。
- `/imports` 页面可改北京时间、采集科目和启停，查看每日额度与请求明细；`collect-now` 可在服务停止时检查或续跑。
- 后端工作循环每 30 秒检查一次，时区数据内嵌；没有额外 cron 依赖。

**M4 尚未开始编码。** 当前没有产品 Windows 业务客户端，也没有安装系统服务。M3 不等于常驻采集已部署；机器关闭或程序退出后不能采集。

## 实际数据与验证

- 原始归档：`C:\work\lock\data\question-bank\2026-11-04-batch01`，保持字节不变；`.gitattributes` 的 `/data/** -text` 不要取消。
- 开发业务库：`C:\work\lock\runtime\server\quizlock.sqlite3`，已导入 200 个身份／199 组来源题面，尚未创建正式家长账号、核准实际课程或发布题目。
- 采集新表已在开发业务库创建。真实额度最后返回 `2026-11-04`、免费计划、已用 200、剩余 0；Windows `collect-now` 记录完成且本次取题 0 条，首批离线导入仍单独统计。此状态不是下次运行时的实时额度，下次以 API 返回为准。
- Linux 真实零额度检查使用独立目录 `C:\work\lock\runtime\linux-collector-smoke`。
- `go test ./...`、`go vet ./...` 已通过；最后的退避状态记录修改后，受影响的 collector 测试再次通过。
- 采集模拟验证覆盖预算、满池储备、成员限额、Retry-After、未知响应、额度不可用、原子重放与回滚、去重、跨日和防重入。
- Windows／Linux x64 `0.3.0-dev` 包已构建；两个平台 `collect-now` 的真实零额度行为通过。
- `python scripts/smoke-web.py` 已通过 Edge headless：建账号、登录退出、来源、课程与采集页、保存采集设置、390 像素宽度无页面横向溢出，页面脚本错误 0。已目视检查采集页手机截图。
- 测试截图和运行日志在忽略的 `output/smoke-web`。临时服务器已退出，没有部署常驻采集或锁屏进程。

下一额度日真实增量采集、连续两个真实 06:00 和 48 小时观察尚未完成；不能将模拟测试写成真实长期运行结果。

## 恢复工作时先做什么

沿用 `docs/superpowers/plans/2026-11-03-windows-v1-implementation-plan.md` 与设计路线，从 M4 继续，不重启规划、不重复申请实施授权。

1. 补齐设备 API 与本机 IPC 契约。计划提到的 `docs/contracts/device-api.openapi.yaml` 和 `docs/contracts/windows-ipc.md` 目前尚不存在，不要当成已实现成果。
2. 实现统一选题解析与预览：可选科目、教材、上下册、题型、年级及单课／闭区间，保存目录版本与课次 ID 快照。
3. 实现设备登记、独立身份、策略版本、控制版本、密码停用事件、永久解锁、重新启用及回执。
4. 实现四类判题、幂等会话与服务端通过状态查询、内嵌答题页，再接即时／定时提醒。
5. 用两台模拟设备完成 M4 验证，再继续编写与编译 Windows 业务客户端。用户已确认暂缺 Windows 虚拟机／测试机，不在日常桌面做锁定、安装服务或修改系统限制。

必须保留的产品规则：

- 所有题目筛选都可空；一组内条件 AND，多组 OR，按规范小题 ID 去重。全空从已发布二至六年级随机，答错排除当前题，少于两题不启用。
- 课程区间包含首尾，按核准目录顺序展开，固定教材身份、lessonIds 与目录版本；端点可确定教材身份，不强制先选全部上级条件。未知条件、跨册、逆序或条件冲突不能当作不限。
- 普通策略下一周期生效；policyVersion 与 controlRevision 独立。答对只解除本轮，从零重新计时。
- 本地管理密码正确或后台永久解锁持续停用定时锁屏，重启和断网保持；后台重新启用须匹配当前 suspensionId，旧命令不能覆盖较新的本地停用。
- 页面、JavaScript、退出进程或 Quit URL 不能授权解锁，Windows 服务查询后端当前周期真实通过状态。
- 提醒独立于锁屏启停，发送后 5 分钟过期，投递和实际展示分别记录，关闭提醒不能解锁。
- 复用 SEB 原有服务，不新增双守护服务，不使用全局 BlockInput，保留中文输入。

## 实现时的注意点

- `storage.Store` 只保留一个 SQLite 连接；未关闭 rows 时不要再次查询，不在网络请求期间持有事务。
- `importer.ImportInTransaction`、`questions.ReserveInTransaction` 已抽出，collector 可以将来源、占位、日志和游标纳入同一事务，不能在外部事务内调用各自会新开事务的包装方法。
- 采集实现位于 `server/internal/collector`，避免放回 importer 后与 questions 形成循环依赖。
- `model.Question.Answer` 标记为 `json:"-"`；后续公开答题响应仍需测试不会泄露答案或私有状态。
- 浏览器表单依赖 `Referrer-Policy: same-origin`，先前已真实验证；不要改回 `no-referrer` 破坏 CSRF 来源校验。
- 新注释中文，所需作者标签只使用 `Author: Shi Chunxiang`；本轮没有子代理授权，直接实施即可。
- 实际教材版本、目录和课次映射仍待家长核准，测试夹具不能混入孩子使用的真实题库。

## 工具链与复现入口

- 实际 Go：`C:\Users\admin\AppData\Local\QuizLock\tools\go1.27.3\go\bin\go.exe`。PATH 中旧 Go 1.20.1 没有替换，优先使用固定路径。
- 后端构建：`powershell -NoProfile -ExecutionPolicy Bypass -File scripts/publish-server.ps1 -Version 0.3.0-dev`。
- 发布脚本使用 CGO_ENABLED=0，恢复原环境变量；该 PowerShell 脚本保持 UTF-8 BOM，兼容 PowerShell 5.1。
- 后端产物在 `output/server/windows-amd64` 和 `output/server/linux-amd64`，两目录均带已授权的 Key 文件，构建产物不提交。
- 本地启动：在 `server` 中执行 `go run ./cmd/quizlock-server --config config.example.json --data-dir ../runtime/server`；如暂不需要真实自动采集，增加 `--import-enabled=false`。源码运行需显式配置 Key 路径，临时可执行文件同级没有 Key。
- WSL Ubuntu 可用，使用 `wsl -d Ubuntu --exec /bin/sh -c '...'`；不要用 `sh -lc`，用户 profile 有既存外部环境路径问题，不修改其 profile。
- SEB 原版依赖源码：`C:\Users\admin\AppData\Local\QuizLock\dependencies\seb-v3.10.3`，commit `ebe28a2553894a5f67d8c69175679f4ca832f73b`，Git tree `454cf5641f97f0946894c94064abf530a6b1715f`。
- MSBuild：`C:\Program Files (x86)\Microsoft Visual Studio\2019\Professional\MSBuild\Current\Bin\MSBuild.exe`。
- .NET 4.8 引用程序集：`C:\Users\admin\AppData\Local\QuizLock\tools\net48-reference-1.0.3\build`；NuGet：`C:\Users\admin\AppData\Local\QuizLock\tools\nuget-6.11.1.exe`。
- 上游 Service、Runtime、Client 已 Release／x64 编译；Runtime 提示缺少可选完整性模块，WiX 安装工程尚未构建。完整构建与恢复记录见 `docs/build-environment.md` 和 M0 验证记录。
- 推送可使用缓存凭据，设置 `GIT_TERMINAL_PROMPT=0`、`GCM_INTERACTIVE=never` 后 `git push origin main`，无需重新询问提交授权。

## 本轮实际变更文件完整清单

以下覆盖 M3 功能实现和本次暂停记录，共 25 个文件。没有删除或重命名，不包括构建产物、测试缓存、运行数据库或未修改的上游依赖。

| 操作 | 完整路径 |
| --- | --- |
| 修改 | `C:\work\lock\README.md` |
| 修改 | `C:\work\lock\docs\implementation-status.md` |
| 新建 | `C:\work\lock\docs\resume-notes.md` |
| 新建 | `C:\work\lock\docs\validation\M3-daily-import.md` |
| 修改 | `C:\work\lock\scripts\smoke-web.py` |
| 修改 | `C:\work\lock\server\cmd\quizlock-server\main.go` |
| 修改 | `C:\work\lock\server\internal\app\app.go` |
| 新建 | `C:\work\lock\server\internal\collector\curriculum.go` |
| 新建 | `C:\work\lock\server\internal\collector\daily.go` |
| 新建 | `C:\work\lock\server\internal\collector\daily_test.go` |
| 新建 | `C:\work\lock\server\internal\collector\journal.go` |
| 新建 | `C:\work\lock\server\internal\collector\settings.go` |
| 新建 | `C:\work\lock\server\internal\collector\settings_test.go` |
| 新建 | `C:\work\lock\server\internal\collector\tizhuang.go` |
| 新建 | `C:\work\lock\server\internal\collector\tizhuang_test.go` |
| 修改 | `C:\work\lock\server\internal\importer\import.go` |
| 修改 | `C:\work\lock\server\internal\questions\review.go` |
| 修改 | `C:\work\lock\server\internal\storage\schema.sql` |
| 修改 | `C:\work\lock\server\internal\web\assets.go` |
| 新建 | `C:\work\lock\server\internal\web\imports.go` |
| 新建 | `C:\work\lock\server\internal\web\imports_test.go` |
| 修改 | `C:\work\lock\server\internal\web\questions_test.go` |
| 修改 | `C:\work\lock\server\internal\web\static\app.css` |
| 新建 | `C:\work\lock\server\internal\web\templates\imports.html` |
| 修改 | `C:\work\lock\server\internal\web\web.go` |
