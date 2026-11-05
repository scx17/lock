# 下次继续入口

记录日期：2026-11-04（本机时区）；本轮真实采集的题源额度日为 2026-11-05。当前只做 Windows 第一版，Android、iOS、电视及 HDMI 切源继续搁置。

## 当前工作区

- 工程根目录：`C:\work\lock`，分支 `main`，远程 `https://gitee.com/shi_chunxiang/lock.git`。
- M3 已有提交 `f5c3e8e`；M4 本轮代码、接口、测试与验收记录留在工作区，尚未自动提交或推送。先运行 `git status --short` 保护已有改动。`AGENTS.md` 是前一轮新建的贡献指南，本轮未修改。
- 免费题源 Key 已获明确授权明文随源码及后端运行包分发，仍在 `server/tizhuang-api-key.txt`；无需重新索取或移出 Git，不在聊天、日志和页面重复输出内容。

## 已完成到哪里

M1 后端、M2 题库审核、M3 每日采集和 M4 多设备答题后台均已完成工程验证。M0 的 Go 与 SEB 上游构建已验证，真实 Windows 桌面隔离与恢复仍未验收。具体证据见 `docs/validation/`。

M4 已实现：

- 十分钟一次性登记凭据、独立设备身份、默认持续停用；家长账号、设备与本轮答题三种权限隔离。
- 可选年级、科目、教材、册次和题型；全空不限，组内交集、多组并集，按规范小题 ID 去重。单课与含首尾区间按核准目录顺序保存 lessonIds 和目录版本，未知或冲突条件不能按不限处理。
- 策略预览／保存／实际供题共用解析器；策略与控制版本独立，普通策略下一周期生效，界面区分待同步、已接收及已生效。
- 永久解锁、绑定当前 suspensionId 的显式启用、本地密码事件补报、控制回执及恢复旧库时控制版本对齐。离线执行启用后再次密码停用、二者一起补报也保持较新的停用。
- 四类判题、整轮题池与答案快照、周期和请求幂等、答错排除当前小题、设备独立查询真实通过状态、恢复完成回执。网页没有解锁授权。
- 内嵌答题页和 KaTeX 0.16.25，本地 WOFF2 字体与许可证齐全，题干及选项按文本展示。
- 即时／定时提醒、按设备独立投递和展示回执、发送后五分钟过期；提醒与锁屏启停独立。
- `docs/contracts/device-api.openapi.yaml` 与 `docs/contracts/windows-ipc.md` 已存在；后者固定 M5 本机通信边界，尚未实现 Windows IPC。

## 今日真实来源库

- 题源返回免费额度日 `2026-11-05`，采集前已用 0／剩余 200；Windows `collect-now` 实际返回 200 条，其中新增 89、来源 ID 重复 111、内容重复 0、冲突 0、未知结果页 0，最终剩余 0。
- UTC `2026-11-05T01:17:18Z` 开始，`01:17:56Z` 完成；20 份完整响应存于 `C:\work\lock\runtime\server\collection\responses`，摘要与采集记录一致。
- `C:\work\lock\runtime\server\quizlock.sqlite3` 当前共 289 个来源身份／288 组来源题面，完整性检查通过。新增保持储备；没有创建正式家长账号、核准真实课程或自动发布题目。
- 首批 `data/question-bank/2026-11-04-batch01` 保持字节不变。不要为重复验证再次消耗今日已用完的额度。
- 未部署常驻服务，真实手动采集不等于自动 06:00 调度；连续两个真实 06:00 和 48 小时观察仍待 M7。

## 已观察的验证结果

- `go test ./...`、`go vet ./...` 通过；最后控制事件顺序修正后，设备与 HTTP 集成测试复测通过，单课和非法裸快照另有回归断言。
- 两台模拟设备分别使用 300／600 秒及独立范围，完成登记、策略、控制、答错／答对、真实通过查询、恢复和提醒回执；越权、旧分配、伪造通过及重复请求验证通过。
- `python scripts/smoke-devices.py` 已通过 Edge headless，含四类题型、中文及全角输入、公式、答错换题、课程区间和多组范围、提醒展示；1440／390 像素检查无页面横向溢出。截图已检查，无明显版式缺陷。
- `python scripts/smoke-web.py` 已通过，既有题库、课程、采集和登录页面保持可用。
- Windows／Linux amd64 `0.4.0-dev` 包已构建；Linux 在 WSL Ubuntu 中独立启动、健康检查与新内嵌资源访问通过，`ldd` 返回非动态程序。
- OpenAPI YAML 与全部引用、KaTeX CSS 的 20 个 WOFF2 引用检查通过；KaTeX npm 包的 SHA-512 已校验。
- 日志与截图在忽略的 `output/smoke-devices` 和 `output/smoke-web`；测试后端及浏览器已退出，临时库未混入真实数据。

## 下一阶段入口

沿用 `docs/superpowers/plans/2026-11-03-windows-v1-implementation-plan.md`，不重启规划、不重复申请已有实施授权。M5 入口要求专用 Windows 环境中 M0 桌面与恢复验证通过。

1. 当前用户已确认暂缺 Windows 虚拟机／测试机。准备可恢复快照的专用环境与管理员权限后，先验证 SEB 的中文输入、多屏桌面隔离和可执行恢复步骤；不能在日常桌面安装服务、锁定或修改系统限制。
2. 达到入口后，从 M5.1 开始：复用已有 SEB 服务加入排除睡眠的累计计时、原子持久状态和恢复授权，再接五秒 HTTP 同步、原生密码停用及事件补报。
3. 按 IPC 契约接入受管 SID／会话助手、SEB 当前桌面提醒和受保护的管理密码入口；不增加双守护服务，不使用全局 BlockInput，不接受网页通过或退出进程直接解锁。
4. 先在专用环境完成单设备三轮标准 300 秒闭环，再进入 M6 故障与 Home／Pro 多设备联调。当前没有产品 Windows 客户端，不能把后端模拟通过写成真实锁屏完成。

## 实现注意点

- SQLite 仅一个连接；必须关闭 rows 再查询，不在网络请求期间持有事务。采集仍使用已有原子入库／游标／日志路径。
- `quiz.Resolve` 供预览和保存，`quiz.Pool` 校验已保存目录快照。`quiz_sessions.pool_json` 私有保存整轮题池与答案；`model.Question.Answer` 仍是 `json:"-"`，不能直接序列化它来保存答案快照。
- `device.Sync` 先保存本地事件、再记录回执；事件内 controlRevision 是产生事件时设备已执行的版本，不能用最新服务器版本替代。
- 设备必须先持久化停用与待报事件，再恢复桌面；只在收到 acknowledgedEvents 后移除事件。启用操作匹配当前 suspensionId，已启用时重复启用不创建周期。
- 备份恢复后设备带有库内未知的更高策略版本时，当前接口返回冲突，不向设备重放旧启用；策略恢复对齐仍属 M6／M7 的备份恢复验收。
- 浏览器管理表单保留 `Referrer-Policy: same-origin`；答题页单独禁止引用来源泄漏，本地 KaTeX 不开启 trust 或第三方 CDN。
- 旧版 Playwright 的字符串等待和默认隐藏光标截图会触发 CSP；新冒烟脚本使用 locator 断言及 `caret="initial"`，不放宽产品脚本策略。
- 新注释中文，所需作者标签只使用 `Author: Shi Chunxiang`；本轮未使用子代理。

## 工具链与复现

- Go：`C:\Users\admin\AppData\Local\QuizLock\tools\go1.27.3\go\bin\go.exe`；PATH 中旧 Go 1.20.1 未替换。
- 后端构建：`powershell -NoProfile -File scripts/publish-server.ps1 -Version 0.4.0-dev`。脚本保持原有 UTF-8 BOM／CRLF，使用 CGO_ENABLED=0 并恢复原环境变量。
- 运行包：`output/server/windows-amd64` 与 `output/server/linux-amd64`，均带已授权 Key 文件；构建产物不提交。
- 本地启动：在 `server` 中执行 `go run ./cmd/quizlock-server --config config.example.json --data-dir ../runtime/server --import-enabled=false`。新表在打开数据目录时创建，运行数据不随源码构建重置。
- WSL：`wsl -d Ubuntu --exec ...`，不要用 `sh -lc` 或修改用户 profile。
- SEB：`C:\Users\admin\AppData\Local\QuizLock\dependencies\seb-v3.10.3`，固定 commit `ebe28a2553894a5f67d8c69175679f4ca832f73b`，当前为未修改的上游构建依赖。
- MSBuild：`C:\Program Files (x86)\Microsoft Visual Studio\2019\Professional\MSBuild\Current\Bin\MSBuild.exe`；.NET 4.8 引用程序集位于 `C:\Users\admin\AppData\Local\QuizLock\tools\net48-reference-1.0.3\build`。
- NuGet：`C:\Users\admin\AppData\Local\QuizLock\tools\nuget-6.11.1.exe`。上游 Service、Runtime、Client 已 Release／x64 编译；完整性模块与 WiX 安装工程仍待接入验收。
