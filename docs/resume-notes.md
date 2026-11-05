# 下次继续入口

## 2026-11-05：授权与本机设置交付

- 当前0.6.0-dev已实现后台1个月／半年／1年／永久授权生成、机器绑定离线粘贴激活，复用serverTime校准内部授权时间。默认用户不改系统时间，不做复杂回拨或硬件校验。
- 用户最终选择未授权只锁屏、不出题；间隔仍可设置，本地密码及后台无条件解锁不受授权、题库或密码就绪影响。后台suspend忽略旧控制版本，保留登录、CSRF和幂等。
- 托盘支持产品授权、本机间隔与年级／科目／上下册／单课／范围、旧密码验证后改密码。本机设置覆盖后台，下一周期生效，可切换回后台；正常设置、改密码和激活不改变启停或计时。
- 已准备固定公钥 `server/internal/license/public-key.txt`；对应签发私钥只在忽略的 `runtime/license-issuer/signing-key.pem`，没有放入源码或运行包。签发服务器须单独配置该密钥，更新不能重置发行密钥。命令见 `docs/licensing-setup.md`。
- Go全量及vet、相关Linux19项、Windows原生编译及原生身份／SEB配置测试、三个Edge冒烟均通过。新冒烟临时准备密钥并以链接参数构建测试程序，不使用正式私钥签发。
- 本轮未启动真实runtime/server、安装服务或锁屏，未消耗题源额度；真实桌面、原生窗口交互、SYSTEM下WCF、安装卸载仍待专用环境。详细证据与包摘要见 `docs/validation/M5-licensing-and-local-settings.md`。

记录日期：2026-11-04（本机时区）；本轮真实采集的题源额度日为 2026-11-05。当前只做 Windows 第一版，Android、iOS、电视及 HDMI 切源继续搁置。

## 当前工作区

- 工程根目录：`C:\work\lock`，分支 `main`，远程 `https://gitee.com/shi_chunxiang/lock.git`。
- M3 已有提交 `f5c3e8e`；M4 基础功能及贡献指南已按用户要求提交为 `d7638ca`。本次错题统计及离线客户端留在工作区，未自动提交或推送。先运行 `git status --short` 保护已有改动，`AGENTS.md` 未修改。
- 免费题源 Key 已获明确授权明文随源码及后端运行包分发，仍在 `server/tizhuang-api-key.txt`；无需重新索取或移出 Git，不在聊天、日志和页面重复输出内容。

## 已完成到哪里

M1 后端、M2 题库审核、M3 每日采集和 M4 多设备答题后台均已完成工程验证。M0 的 Go 与 SEB 上游构建已验证，真实 Windows 桌面隔离与恢复仍未验收。具体证据见 `docs/validation/`。

M4 已实现：

- 十分钟一次性登记凭据、独立设备身份；家长账号、设备与本轮答题三种权限隔离。首次同步接受客户端已有启停状态，离线首次安装配置密码后默认启用，已停用不被重新启用。
- 可选年级、科目、教材、册次和题型；全空不限，组内交集、多组并集，按规范小题 ID 去重。单课与含首尾区间按核准目录顺序保存 lessonIds 和目录版本，未知或冲突条件不能按不限处理。
- 策略预览／保存／实际供题共用解析器；策略与控制版本独立，普通策略下一周期生效，界面区分待同步、已接收及已生效。
- 永久解锁、绑定当前 suspensionId 的显式启用、本地密码事件补报、控制回执及恢复旧库时控制版本对齐。离线执行启用后再次密码停用、二者一起补报也保持较新的停用。
- 四类判题、整轮题池与答案快照、周期和请求幂等、答错排除当前小题、设备独立查询真实通过状态、恢复完成回执。网页没有解锁授权。
- 内嵌答题页和 KaTeX 0.16.25，本地 WOFF2 字体与许可证齐全，题干及选项按文本展示。
- 即时／定时提醒、按设备独立投递和展示回执、发送后五分钟过期；提醒与锁屏启停独立。
- `docs/contracts/device-api.openapi.yaml` 与 `docs/contracts/windows-ipc.md` 已更新至0.5，包含题库增量、作答补报、状态心跳及已实现的Windows IPC。

错题扩展已完成：

- 新表 `quiz_question_stats` 按设备与小题 ID 保存作答、答错、最近时间及强化档位，与判题／换题／请求日志同一事务提交。重复请求不重复统计，失败事务不会留下计数。
- 当前权重为 `1 + 2 × review_level`，档位范围 0～4；答错升一档、答对降一档。首次出题与答错换题共用加权逻辑，题池仍由原设备策略及本轮快照限制，不引入范围外题，刚答错的小题仍被排除。
- 家长侧 `/mistakes` 与 `GET /api/admin/mistakes` 支持全部设备汇总、设备筛选和每页 30 条记录。历史错题在权重回落或撤回后保留；汇总题数按小题 ID 去重，列表按设备分别记录。
- 旧日志不推断回填，统计从此功能启用后的有效判题开始；题干展示当前题库条目。设备和网页答题令牌无权读取统计。
- Go 全量测试与静态检查通过，Linux 原生新增四项测试通过，扩展后的 Edge 冒烟通过。桌面表格和 390 像素卡片布局、设备筛选与空状态已检查，记录见 `docs/validation/M4-mistake-statistics.md`。

## 今日真实来源库

离线客户端本轮没有启动或迁移下列真实库，没有消耗新的题源额度；服务器首次启动0.5时会额外导入8道自编起步题，不能计作新增题源来源。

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
- Windows／Linux amd64 `0.4.0-dev` 的独立启动与内嵌资源已验证；本次错题扩展更新为 `0.4.1-dev`，两平台构建通过，Linux 上统计、加权、并发回滚和分页测试通过。
- OpenAPI YAML 与全部引用、KaTeX CSS 的 20 个 WOFF2 引用检查通过；KaTeX npm 包的 SHA-512 已校验。
- 日志与截图在忽略的 `output/smoke-devices` 和 `output/smoke-web`；测试后端及浏览器已退出，临时库未混入真实数据。

## 下一阶段入口

沿用原实施计划及 `docs/superpowers/plans/2026-11-04-offline-client.md` 增补，不重复申请已有实施授权。用户选择安装包自带已审核题库，首次启动完全离线；不需要再次询问。M5 代码、编译和模拟验证已完成，Windows真实桌面验收仍保留待验。

1. 当前仍无专用 Windows 测试环境；不得在日常桌面安装服务、锁定或修改系统限制。获得环境后先验证安装、SYSTEM 下WCF、中文输入、多屏隔离、管理员停止服务与恢复步骤。
2. 使用 `output/client/quizlock-windows-x64-0.5.0-dev.zip`，先无服务器完成三轮标准300秒锁屏、答错／答对、真实桌面恢复，再验证网络连接与增量题库。
3. 验证密码持续停用、后台启用／停用、提醒、服务或助手崩溃、睡眠和整机重启；然后进入M6两设备Home／Pro联调。当前编译及模拟不代表这些验收完成。
4. M7仍保留真实HTTPS部署、备份恢复、连续两次06:00和48小时观察。一次性登记响应丢失及服务器旧备份的序号缺口尚无自动恢复，冲突时保留待报，不伪造成功。

## 离线客户端实现与验证

- `server/internal/offline` 为私有本地引擎，`starter` 内嵌8道自编基础题及复核表，`catalog` 保存已发布库不可变增量。首次全库、300秒；密码设置后启用，标准答案不进入浏览器。
- 单一SEB服务托管Go子进程，私有stdin/stdout；助手和SEB复用原Communication的WCF NetNamedPipe，验证受管SID及SYSTEM服务身份。SYSTEM生成Program Files下只读配置，Runtime拒绝其他配置与重载。
- 题库分页全部校验后原子切换；冻结当前周期，完整同步后下一周期使用新题池。服务器撤回不被安装包重新发布，空服务器题库不偷偷回填起步包。
- 本机错题立即强化，重连批量补报；服务器按原版本重新判题，设备sequence有序，重复幂等、批次失败回滚。后台每5秒刷新，15秒无心跳显示离线，状态为最后确认值。
- Go全量及vet通过；205条分页边界、游标重置、审核撤回、补报乱序／版本／原子性有测试。Windows原生身份及真实SEB配置映射通过；四类离线页面、重连补报、在线转离线和既有浏览器冒烟通过，证据见 `docs/validation/M5-offline-client.md`。
- `scripts/publish-client.ps1` 从固定提交新建唯一构建副本，依次构建Contracts、Windows DLL、Service、Browser、Client、Runtime、Agent及NativeTests；后者通过才打ZIP。原上游目录未修改。

## 实现注意点

- SQLite 仅一个连接；必须关闭 rows 再查询，不在网络请求期间持有事务。采集仍使用已有原子入库／游标／日志路径。
- `quiz.Resolve` 供预览和保存，`quiz.Pool` 校验已保存目录快照。`model.Question.Answer` 仍是 `json:"-"`；私有catalog DTO显式携带答案，只供设备引擎。公开网页始终使用 `quiz.Project`。
- `device.Sync` 先保存本地事件、再记录回执；事件内 controlRevision 是产生事件时设备已执行的版本，不能用最新服务器版本替代。
- 设备必须先持久化停用与待报事件，再恢复桌面；只在收到 acknowledgedEvents 后移除事件。启用操作匹配当前 suspensionId，已启用时重复启用不创建周期。
- 备份恢复后设备带有库内未知的更高策略版本时，当前接口返回冲突，不向设备重放旧启用；策略恢复对齐仍属 M6／M7 的备份恢复验收。
- 浏览器管理表单保留 `Referrer-Policy: same-origin`；答题页单独禁止引用来源泄漏，本地 KaTeX 不开启 trust 或第三方 CDN。
- 旧版 Playwright 的字符串等待和默认隐藏光标截图会触发 CSP；新冒烟脚本使用 locator 断言及 `caret="initial"`，不放宽产品脚本策略。
- 新注释中文，所需作者标签只使用 `Author: Shi Chunxiang`；本轮未使用子代理。

## 工具链与复现

- Go：`C:\Users\admin\AppData\Local\QuizLock\tools\go1.27.3\go\bin\go.exe`；PATH 中旧 Go 1.20.1 未替换。
- 后端构建：`powershell -NoProfile -File scripts/publish-server.ps1 -Version 0.5.0-dev`；客户端构建：`powershell -NoProfile -File scripts/publish-client.ps1 -Version 0.5.0-dev`。PowerShell脚本UTF-8 BOM／CRLF，构建恢复原环境变量。
- 运行包：`output/server/windows-amd64` 与 `output/server/linux-amd64`，均带已授权 Key 文件；构建产物不提交。
- 本地启动：在 `server` 中执行 `go run ./cmd/quizlock-server --config config.example.json --data-dir ../runtime/server --import-enabled=false`。新表在打开数据目录时创建，运行数据不随源码构建重置。
- WSL：`wsl -d Ubuntu --exec ...`，不要用 `sh -lc` 或修改用户 profile。
- SEB：`C:\Users\admin\AppData\Local\QuizLock\dependencies\seb-v3.10.3`，固定 commit `ebe28a2553894a5f67d8c69175679f4ca832f73b`，当前为未修改的上游构建依赖。
- MSBuild：`C:\Program Files (x86)\Microsoft Visual Studio\2019\Professional\MSBuild\Current\Bin\MSBuild.exe`；.NET 4.8 引用程序集位于 `C:\Users\admin\AppData\Local\QuizLock\tools\net48-reference-1.0.3\build`。
- NuGet：`C:\Users\admin\AppData\Local\QuizLock\tools\nuget-6.11.1.exe`。修改后的Service、Browser、Runtime、Client及助手已Release／x64编译；可选完整性模块未包含。当前提供ZIP加管理员PowerShell安装，不是WiX／MSI。
