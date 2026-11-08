# Windows 本机通信契约

本文件描述 `0.7.1-dev` 已实现的本机边界。周期、授权和判题由服务托管的本地引擎执行，后台签发四档授权码并管理设备；授权期间断网不阻断答题，未授权不出题、只锁屏，密码及后台解锁始终可用。真实SEB桌面隔离与恢复仍需专用Windows环境验收。

## 通道与调用身份

只注册一个 Windows 服务 `QuizLock`，复用固定 SEB v3.10.3 的 Service 和 Communication。服务在 Session 0 运行，用户助手及 SEB 在受管 Windows SID 对应的用户会话运行。

| 通道 | 实现与权限 |
| --- | --- |
| 助手／SEB ↔ 系统服务 | 原 SEB ServiceHost 扩展 WCF NetNamedPipe Transport，地址 `net.pipe://localhost/quizlock/service/quizlock`；Windows 传输认证并签名加密 |
| 系统服务 → 本地 Go 引擎 | 服务创建隐藏子进程，使用继承的私有 stdin/stdout 管道，一行一个 JSON 请求／响应；无 TCP 管理端口 |
| CEF 网页 ↔ 本地 Go 引擎 | 只监听 `127.0.0.1`，公开本轮题面、提交答案及安全概要；答题令牌没有管理权限 |
| 本地引擎 ↔ 后台 | 独立设备 Bearer；跨机器使用验证证书的 HTTPS；心跳、题库和作答补报分别执行 |

WCF 客户端验证服务端为 SYSTEM SID，防止普通账户冒充系统服务。服务检查 Windows 调用身份为已配置的受管 SID、报告进程归属及相关进程的会话／可执行文件路径。SEB 启动配置由 SYSTEM 写入 `Program Files\QuizLock\Profiles`，普通用户只读；Runtime 必须从当前受保护配置启动。

所有正文使用 camelCase，时间为 UTC RFC3339，间隔为秒。标准答案、设备凭据和 bcrypt 管理密码哈希保存在 `%ProgramData%\QuizLock\client`，仅 SYSTEM／管理员访问；网页不取得这些内容。

## 消息与权限

WCF 请求包含 `op` 与调用 `pid`，只允许下列操作，不能转发任意引擎命令。

| 操作 | 用途与检查 |
| --- | --- |
| `status` | 助手读取当前周期、剩余时间、题面地址、提醒及恢复授权；服务附加当前只读配置路径 |
| `enable` | 受管账户显式启动守护，无需验证密码，但必须已配置恢复密码、已完成桌面恢复且不在安装更新；已启用时幂等，不重置当前周期 |
| `profile` | Runtime 核对当前 SYSTEM 生成的配置路径，并检查调用程序路径与用户身份 |
| `started` | 助手报告 Runtime PID，校验受管用户、会话、程序路径和本轮 token；不表示已锁屏 |
| `ready` | SEB 客户端在服务确认当前桌面会话已启动后，带 cycleId 与 token 确认界面就绪 |
| `authorize` | 使用本轮 token 查询引擎持久化授权；网页通过标记、外部 URL 和进程退出不能产生授权 |
| `password` | 原生密码对话框传入密码；本地引擎限速验证，正确时先持久化持续停用再授权恢复 |
| `restored` | 助手确认 SEB 会话及本轮 Runtime 已退出，再向引擎提交当前 cycleId 的恢复回执 |
| `displayed` | 原生窗口实际展示提醒后提交 deliveryId，持久去重并等待重连补报；关闭提醒不授予恢复 |
| `activate` | 提交licenseCode，验证Ed25519签名、机器码和期限后保存；不改变周期、计时或持续停用 |
| `settings` | 读取本机／后台待生效设置及缓存教材、课次，不返回标准答案或密码哈希 |
| `saveSettings` | 密码验证后保存useLocal和policy，下一周期生效；不能授予恢复 |
| `changePassword` | 验证password与newPassword后更新哈希，不授予恢复或持续停用 |
| `checkUpdate` | 唤醒独立更新检查任务，立即返回，不阻塞心跳及远程解锁 |
| `requestUpdate` | 验证管理密码及预期releaseId，只确认指定版本的下载与安装；不改变启停、周期或计时 |

版本更新的 `beginUpdate` 和 `updateLaunchFailed` 仅由系统服务直接向引擎调用，不属于WCF白名单。服务同时检查SEB会话与Runtime已退出，引擎原子检查阶段为Counting、Exempt或NotReady，才暂停计时并启动私有目录中的独立更新器。更新器校验签名和包摘要后替换程序、等待正确版本及服务PID的健康回执；失败恢复旧目录。计划、结果及健康回执只在受保护数据目录中交换，网页不能调用。

服务到引擎的私有协议包含表中业务操作，其中WCF的 `ready` 转为引擎 `started`，profile与进程归属验证留在原生服务。安装配置通过管理员执行configure子命令；网页没有设置、激活、密码或恢复管理接口。

禁止接受 `passed=true`、JavaScript 消息、Quit URL、进程退出或配置重载作为恢复授权。SEB 正常退出路径均先查本地授权；只有本地真实判题通过、密码持续停用、后台持续停用或管理员停服务可以进入对应恢复流程。

## 持久状态与执行顺序

本地SQLite还保存签名长码、本机策略覆盖、课次元数据、授权时间偏移及上次校准时间。关键变化原子写入，锁屏经过时间每五秒检查点，Windows用排除休眠的QueryUnbiasedInterruptTime；授权期限用UTC日历时间加已保存偏移，在线从心跳serverTime刷新，不修改Windows时钟。

1. 首次内置8道已核对题目，配置密码后默认300秒、全库；授权后出题，未授权周期只锁屏。周期开始冻结策略、题池与lockOnly，激活和设置下一周期生效，后台解锁始终优先。
2. 到期为 `StartingQuiz`，私有界面就绪回执后为 `Locked`。本地判题答错换题，答对先保存 `Restoring` 授权，再由 SEB 恢复；恢复回执成功后才创建下一完整周期。
3. 密码正确时同时保存持续停用、eventId、suspensionId、递增 sequence 和事件当时的 controlRevision。重连先补报事件；仅 acknowledgedEvents 能移除待报项。
4. 后台控制按 revision 幂等；后台 `enable` 必须匹配当前 suspensionId，旧启用不能清除较新的本地停用。本机 `enable` 无需密码验证，持久保存有序 `local_enable` 事件，重新联网后与密码停用按序补报。已启用时重复启用不重置周期，普通策略不隐式启用。
5. 题库完整分页并校验内容及链摘要后原子切换。网络失败、不完整或迟到响应保留旧缓存；服务器撤回后不重新用起步包覆盖。当前周期仍使用冻结快照。
6. 离线作答持久化并立即调整本机错题权重；重连按设备 sequence 补报，由服务器核对不可变题目版本并重新判分，重复补报不重复计数。
7. 提醒按 deliveryId 保存展示回执，过期不补弹。管理员正常停服务暂停计时，崩溃／重启保留已存周期进度；网络或 UI 失败不授予恢复。
8. 本机设置优先于后台，可取消覆盖；范围按缓存核准目录位置及ID排序解析。课次最后一道题撤回时保留已知端点；目录版本改变需重新确认。设置及密码更改不隐式解锁或停用。
9. 后台suspend不检查授权、题库、密码就绪或旧页面版本，仍保留管理登录与CSRF。收到后先持久化停用和恢复授权，再恢复桌面；网络断开时等待下次同步。

身份及真实 SEB 配置解析映射已在原生测试中验证，本地网页和断网／重连已在临时目录验证。中文输入法、多屏、SYSTEM 下的完整 WCF 调用、安装卸载、服务崩溃与真实桌面恢复仍需专用 Home／Pro 环境；不在日常桌面执行锁定测试。
