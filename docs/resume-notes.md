# 下次继续入口

## 2026-11-09：Windows 启动时默认开启守护

- 用户确认目标为192.168.5.181，并最终明确重新运行默认开启、不沿用上次停用。此前跨重启保留停用的约定已替换，AGENTS.md及三端／后台说明同步更新；本次运行内仍可验密码停用。
- 已整包部署Windows0.7.3-dev，实际服务PID9128及健康版本一致，启动类型Auto。原密码、绑定、授权、题库、策略、作答、当前周期和奖励保留，当前enabled／Counting。程序及私有数据备份见M13。
- 共用Engine.Start只在客户端进程启动时执行，旧停用自动启用并追加有序local_enable；已启用周期与未完成恢复授权保留，只读检查及配置命令不启动守护。Windows和Linux实际新引擎在隔离目录验证停用→退出→重跑自动启用通过，原生、Go全量及vet通过。
- Android删除旧guardStarted门禁，0.3.2-dev（9）的AAR、APK、测试及Lint通过，但没有发布或安装到手机。K60仍是0.3.0-dev（7），此前MIUI机主验证尚未完成；新启动规则不能记为真机已生效。iOS仍未实现。后台文案与补报回归同步，运行中的后台未替换。
- 旧版手动恢复后真实300秒到期已进入StartingQuiz并产生作答；监视脚本未确认独立桌面，不计专项通过。新版已核对版本及周期保留，没有执行整机重启验收。完整包在output/client/quizlock-windows-x64-0.7.3-dev.zip，证据在output/windows-autostart/，详见 [开机启动与守护恢复](validation/M13-windows-autostart.md)。

## 2026-11-08：Android 按 Windows 对齐，最终补丁等待系统验证

- Android改用 `server/mobilecore` 的 Go Mobile AAR，复用Windows同一 `internal/offline`／`offlinehttp`：离线四类判题、休息、一次性奖励、错题、授权和本地设置。删除原Android计时与密码逻辑，Kotlin仅负责原生平台组件；新增移交资料合同与一次性导入回归。
- 0.2.4-dev（6）已通过应用内更新和系统安装升级到0.3.0-dev（7），真实K60完成旧身份、机器码与停用状态保持，原密码验证后升级bcrypt。旧演示授权用固定发行密钥重签同机器码和原期限，演示服务已换固定公钥且数据／身份保留。
- 已实测原生30秒专项设置与免密启用、后台等待到期全屏、本机断网错题换题及通过、奖励分配、休息计时暂停和恢复、媒体音量131→0→131、家长页Home恢复、错误密码拒绝和原密码停用。休息边界使用私有测试状态推进，不能计作自然完整30／10分钟。
- 独立测试APK被MIUI拒绝一次，未重试、未记专项通过。真实验证使用正式应用；共用Go全量及vet、Android构建/JVM/Lint通过。`scripts/smoke-android.py` 已改为隔离共享引擎测试目录，不再使用旧在线引擎阶段。
- 已恢复后台300秒策略并去掉30秒本地覆盖，手机保持原停用状态；专用后台和ADB映射已恢复，离线待报2次已补报为0。私有迁移与快照只在 `runtime/android-parity/`，不要清除绑定或泄露材料。
- 最终0.3.1-dev（8）补丁已构建、发布并经应用内下载校验；MIUI出现“答题锁屏频繁安装应用”要求机主风险验证，已用异步问题请用户在手机完成。当前真实安装版本仍7，须在用户完成后继续系统确认、核对实际版本8与数据；禁止绕过验证或把构建通过当已部署。详细证据见 [对齐验证](validation/M12-android-windows-parity.md)。

## 长期要求：所有平台保持功能一致

- 用户明确要求 Windows、Android、iOS 保持功能一致；后续任何单端功能、规则或行为修复都要同步落实其他平台和后端，并分别验证。该约定已写入根目录 `AGENTS.md`，后续对话同样遵循。
- 共同语义包括5分钟基础出题、基础使用10分钟后休息30分钟、只延后下一次的一次性奖励、启用无需密码、敏感操作验密，以及题库、授权、在线更新和状态恢复。
- 当前Android已完成共用引擎与核心离线业务对齐，最终补丁安装待系统验证；iOS客户端尚未实现。未交付和未实测项分别跟踪，不能宣称三端已经一致。平台限制与业务规则区别记录，不以原生方式不同为由忽略功能。

## 2026-11-08：今日题库已同步 Windows

- 用户澄清“更新到 Windows”指今日新题库。已在192.168.5.181保留原162题，增量加入94道核准小题，本地共256题；新题在下一周期使用，当前冻结题池与守护计时保持，程序仍0.7.2-dev。
- 今日100个不同来源中核查拆分33个，得到数学58题、语文36题；其余67个来源保留待审。修正明确的算术与选项错误，逐题正确／错误输入验证通过，记录在 `data/question-bank/2026-11-08-batch01/reviewed-questions.json`。
- 使用现有 `Engine.ApplyDelta` 原子导入并逐条核对，保留当前库所有原题、密码、授权及记录，未配置新后台地址；cache游标现为 builtin、revision94、digest见 `output/windows-bank/import.log`。后续增量必须以实际新游标为起点，不能假定仍为0。
- 原始归档在该机私有 `client\question-bank\2026-11-08\`，维护数据备份路径在忽略的 `output/windows-bank/package.json`。临时维护程序已删除，证据见 [同步验证](validation/M11-windows-question-bank.md)。后台教材课次仍待归类，未虚构课程发布状态。

## 2026-11-08：Windows 一次性奖励与今日采集

- 用户反馈5分钟题目锁屏消失，查得旧 `intervalBonusSeconds=1800` 永久跨轮保留，使基础300秒一直被延为2100秒；用户选择保留奖励，但只延后下一次，用完恢复原间隔。
- 当前出题奖励、下一轮待用奖励和下次休息奖励已独立持久化并分别消费，保留每题5分钟和最多30分钟；删除旧永久字段。重启及重复提交不重复发放，休息不消耗独立的出题奖励。
- 已整包部署0.7.2-dev到192.168.5.181，密码、授权、身份、题库、策略和作答记录保留。基础出题300秒，旧永久奖励已移除；已按当前轮到期启动题目，SEB双进程运行且页面请求确认。守护保持启用，没有替用户答题或解锁。见 [奖励修复验证](validation/M10-windows-rewards.md)。
- Go全量与vet通过，新回归覆盖跨轮、重启、重复提交及休息奖励消费；完整包在 `output/client/quizlock-windows-x64-0.7.2-dev.zip`。
- 题源2026-11-08免费额度200条已采完，返回200条／去重100个来源ID，新增89条、来源重复111条，剩余0。归档在 `data/question-bank/2026-11-08-batch01/`，本机私有业务库在 `runtime/server/`；20份响应摘要与完整性校验通过，未自动发布新题。见 [采集记录](validation/M3-daily-import.md)。

## 2026-11-07：Windows 本机启动与实际更新

- 用户补充 Windows 尚未更新且缺少启动入口。已在 `192.168.5.181` 将原0.7.0-dev整包更新至0.7.1-dev，三处桥接 DLL 一致，服务健康版本与 PID 核对通过；原密码、授权、题库、身份、策略和奖励均保留。
- 桌面和开始菜单快捷方式使用 `--settings` 打开控制面板，托盘双击也可进入；本机“启动定时锁屏（无需密码）”已接入受保护的 WCF 与私有 Go 引擎。密码停用后可本机重新启用，无需后台；已启用不重置周期，桌面恢复中与更新安装中不可重新启用。
- Windows 高 DPI 实测发现原740高度的设置窗口超出屏幕，已按工作区限制初始大小，并固定关闭按钮；关闭设置与控制面板不停止守护。
- 真实交互会话点击测试通过：无需密码启动、设置关闭、关闭主窗后继续计时、重新打开周期不变及单助手。最终守护保持启用，控制面板供用户查看；当前基础300秒加原1800秒奖励共2100秒，未擅自清零。该机尚未配置后台地址，本轮不宣称在线自动更新或完整2100秒／真实 SEB 锁屏已验收。
- Go 全量与 vet、Windows 原生构建和配置映射测试均通过。安装包在 `output/client/quizlock-windows-x64-0.7.1-dev.zip`，证据在 `output/windows-local-enable/`，详细结果见 [Windows 本机启动验证](validation/M9-windows-local-enable.md)。原程序和私有数据备份留在该机，源码与日志不包含实际密码。

## 2026-11-07：Android 本机启用与关闭设置

- 用户明确要求启用无需密码验证。Android 首页“启用守护”直接开始计时，停用和敏感设置仍需家长密码；已启用时按钮禁用，重复打开不重置周期。首页右上角“关闭设置”和家长设置弹窗“关闭”均已加入。
- 本机 `local_enable` 与 `password_suspend` 共用有序、持久化、幂等补报；离线先停用再启用时旧答题会话作废，重复补报不取消新会话；后台命令按已执行控制版本协调。Windows 的原事件字段不变。
- K60 已通过 App 内下载和系统界面从0.2.3-dev（5）升级到0.2.4-dev（6）。实测无密码启用、后台 Counting、设置弹窗关闭、关闭首页后服务继续及重开周期不变；验证密码停用后已恢复测试前停用状态，留给用户自行点击启用。
- Go 全量及 vet、Android 七项 JVM 测试和 Lint 通过；没有安装额外测试 APK或运行模拟器。APK 与真机证据在 `output/android/`、`output/android-updates/`，记录见 [本机启用验证](validation/M8-android-local-enable.md)。保留演示服务器已同步更新，绑定、授权和密码保持，私有信息仍只在忽略的运行目录。

## 2026-11-07：Android 内置在线更新

- Android 已在 K60 真实从0.2.0-dev（2）经 App 内下载、签名校验和系统确认升级到0.2.3-dev（5）。默认构建版本已对齐；发布时用 `scripts/publish-android.py --version-name ... --version-code ...` 同时递增版本。
- 后台“客户端版本”新增独立 Android 区域与 APK 校验；接口和表与 Windows 分开，Android 使用 APK 自身签名验证身份，无需 Windows 更新签发密钥。
- 安装统一采用系统 APK 界面、受限 FileProvider 缓存路径和 AndroidX Activity Result；MIUI 不工作的会话式路径已删除，无厂商回退分支。
- 下载错误密码、损坏包、错误签名、取消重试、真实覆盖安装、升级后数据与原密码、原停用状态保留均通过；当前手机保持更新前停用状态，勿自行启用。MIUI 升级后回收过悬浮窗权限，已恢复原授权。
- 保留演示服务器已更新 Android 发布接口，资料仍在私有 `runtime/android-demo/active.json` 和 `runtime/android-update-test/`，不要删除绑定或泄露密钥／密码。自动化测试 APK 已卸载。最终报告与截图在 `output/android-updates/`，说明见 [Android 在线更新](android-updates.md)和[验证记录](validation/M7-android-updates.md)。

## 2026-11-07：Windows 管理密码调整

- Windows 本地管理密码设置和修改均支持6～72个UTF-8字节，安装脚本提示和原生修改密码说明已对齐；新增六位密码、错误旧密码、长度边界、重启保留及不重置周期的回归验证。
- 已按用户指定值更新 `192.168.5.181` 上的 QuizLock 本地密码哈希，服务恢复为 Running，确认引擎换新进程加载，读库校验通过。实际密码不写入仓库文档或源码默认值；本次没有替换该机完整客户端安装。
- 维护只更新私有数据库中的 `password_hash`，事务确认状态 JSON 未改变，旧哈希备份保留在该机受保护的客户端数据目录中。远程临时维护程序与脚本已删除；未通过执行解锁来做验证。

## 2026-11-07：Android 首版与 K60 真机联调

- Android 手机端已启动，源码在 `client/android/`，为原生 Kotlin 在线客户端；Windows 离线引擎与其他已有工作区改动保留。
- 用户明确要求不运行模拟器。当前使用用户指定的 Redmi K60，经 Wi-Fi ADB 配对连接；端口以手机无线调试页面当前显示为准，配对码不保存在仓库。
- K60 实测：Xiaomi 23013RK75C／mondrian、Android 13／API 33。绑定、授权、策略下一周期生效、真实答题覆盖层、错题换题、通过确认、断网家长密码、重连补报及后台启停回执的完整隔离联调已通过。
- 家长密码使用独立原生 Activity，避免覆盖层输入时的键盘问题。在线网页不再显示 Windows 离线奖励和 Ctrl+Q 文案。
- 最终测试记录在 `output/smoke-android/result.json`。Home 问题修正后已改为到时持续覆盖桌面和普通应用，删除应用列表、前台应用识别和使用情况访问权限；真实 30 秒、连续三次 Home 及家长页 Home 恢复已通过。
- 自动回归绑定已清理，另为用户保留普通 APK 运行的手工锁定演示；不要把它当作无用测试数据删除。该演示进程、端口和临时家长密码在被忽略的 `runtime/android-demo/active.json`，截图 `output/android-demo/home-locked.png`，下一周期 300 秒。独立测试 APK 已卸载。用户可用原生家长密码解锁并持续停用。
- 底部导航栏透出已修正：窗口范围从 `[0,90][1080,2276]` 扩展为 `[0,0][1080,2400]`，系统栏区域使用不透明底色，题目按安全间距排布。当前演示保留，家长密码未变；最新定向真机报告在 `output/android-demo/navigation-coverage.json`，截图 `after-navigation.png`。自动联调脚本已加入基于实际窗口范围与屏幕尺寸的覆盖检查。
- 构建输出 `output/android/quizlock-android-0.1.0-dev-debug.apk`；构建、五项单元测试、Lint、Go 全量测试与 vet 通过。使用说明见 [Android 客户端](android-client.md)，验收边界见 [Android 首版验证](validation/M6-android-client.md)。
- 后续仍需完整 300 秒间隔、真实重启、长时间厂商保活和输入法专项验收。不要把 30 秒与加速到期测试当作完整 300 秒实跑，也不要把当前在线首版描述为包含 Windows 离线题库或休息轮次。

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
