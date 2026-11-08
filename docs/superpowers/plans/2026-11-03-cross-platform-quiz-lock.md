# 跨平台定时答题与应用限制：开源选型与实施计划

状态更新（2026-11-07）：用户已要求启动 Android 手机端，当前按原生 Kotlin 实现，使用说明与实际范围见 [Android 客户端](../../android-client.md)。本文中的 React Native／Expo 选型保留为历史方案，不作为已实现能力；iOS／iPadOS 和电视适配仍搁置。Windows 方案仍以 [Windows 第一版技术方案与实施路线](2026-11-03-windows-v1-design-and-roadmap.md) 为准。

日期：2026-11-03。本文仅规划，不代表已实施或通过实机测试。

## 1. 已确认的需求

- 客户端覆盖 Windows 专业版／家庭版、Android、iOS／iPadOS。Windows 允许管理员部署；移动设备是孩子日常使用的个人手机／平板，不以受监管设备或 kiosk 模式作为前提。
- 新增 Android 电视的 HDMI 信号源模式：当前目标为创维 75A4E，无厂商授权；系统版本、是否可安装自制 APK、是否能开启 ADB 均未确认。要求观看 HDMI 时到时进入答题界面，答对或家长密码解锁后恢复原 HDMI 画面。
- 优先修改开源方案，复用已有锁定、密码退出和恢复能力。
- 服务端设置锁定间隔。例如设置为 300 秒：程序开始运行后计时，满 300 秒进入答题界面；答对一题解锁，恢复桌面后从零重新计时，再过 300 秒锁定。
- 上述经过时间规则保留为 Windows／Android 的原有要求。用户已接受 iOS 的平台差异：由家长选定应用，累计使用满设定时长后屏蔽这些应用；孩子打开答题 App，答对后恢复使用，并重新累计。不能将 iOS 的使用量阈值伪装成后台每 300 秒锁定整机。
- 题库在服务端维护，以选择题为主，也支持需要键盘输入的题目。
- 题目面向深圳 2026 年使用教材的小学二年级，可选择科目、教材册次、具体单元／课，并混合选择题型。
- 题源优先免费；不购买收费题库 API，免费来源不足时采集公开可访问的练习页面，整理到自己的服务端题库。
- 答案错误时继续锁定并更换题目。
- 按特定快捷键弹出密码框，密码正确可以直接解锁。
- 答题期间可以操作键鼠；需要限制切换到其他应用、普通关闭窗口和通过快捷键结束程序。

采用以下明确默认值，便于开始实施：

- 每轮答对一题即可解锁；密码解锁也重新开始下一轮计时，不永久停止程序。
- Windows 密码入口沿用 SEB 的 `Ctrl+Q`；Android／iOS 提供原生“家长解锁”入口，避免依赖手机上不存在的物理快捷键。
- “答错换题”指题目答案错误；密码错误仅提示并保留锁定，取消密码框返回当前题目。
- Windows／Android 的经过时间计时不因键鼠空闲或重新打开界面而清零；休眠及不可运行期间的处理按系统计时源验证。Windows 自身锁定期间如果到时，记录待锁状态，用户返回会话后立即进入答题界面。iOS 只累计被选应用的前台使用时间，离开这些应用时不继续消耗使用额度。
- 服务端修改间隔或题库后，从下一轮开始采用新版本，当前轮不因拉取配置而重置。
- 首版在线获取题目和判题；网络异常时保留本地密码解锁和连接重试，不自动放行。离线答题不纳入首版。
- 首版按设备独立累计、独立解锁；Windows 覆盖单个受管账号的本地交互会话，远程桌面与多人并发不纳入首版。跨设备合并使用时长不是当前需求。
- 电视的“进入答题”是切回电视内置系统中的本产品界面，不假设 Android 是一个标准 HDMI 输入项；HDMI 输入属于电视硬件／系统播放路径，不能仅依靠手机端应用使用量拦截模块控制。

## 2. 开源选型结论

采用“统一题库与答题页面＋按平台实现限制能力”：Windows 保留 SEB；Android／iOS 使用一套 React Native／Expo 移动客户端，优先修改已支持两端的开源应用限制模块。跨平台不意味着用同一段普通 UI 代码获得三个系统的锁定权限。

电视端单独使用 Kotlin＋WebView 薄客户端，复用题库和答题页面，优先验证系统公开 TIF／Intent 入口，不引入未经验证的厂商 SDK，也不把手机端的包名拦截当成 HDMI 控制。

| 项目 | 已核对的能力及许可 | 决定 |
| --- | --- | --- |
| SEB for Windows，`v3.10.3`，MPL-2.0 | 独立桌面、键盘拦截、密码退出、Windows 服务及恢复 | Windows 底座，保留 C#／WPF／.NET Framework 4.8 和现有 CEF |
| `expo-app-blocker`，已核对 npm `0.1.77`，MIT | Android 的 UsageStats、前台服务、覆盖层；iOS 的 FamilyControls、ManagedSettings、DeviceActivity 与系统扩展；已有按被限制应用使用量消耗额度的实现 | 移动端首选 fork，复用原生限制模块并接入本产品的答题授权流程 |
| TimeLimit，GPL-3.0 | 完整 Android 家长控制应用；本地模式免费，有应用限额、密码与权限状态提示 | Android 能力参考及备选，不把其商业联网服务作为本项目依赖 |
| `react-native-device-activity`，MIT | iOS 的应用选择、使用阈值、系统扩展动作和屏蔽配置 | 低层接口备选；首版不与同职责模块重复安装 |

Stretchly、Workrave 仍偏向桌面休息提醒，不能替代移动平台的应用限制机制。SEB 的 Apple 客户端也不能解决 Android 及本次个人手机的家庭应用使用限制，因此不把 SEB 当成全部平台的统一客户端。

客户端统一复用服务端的答题页面，分别由 Windows CEF、Android WebView、iOS WKWebView 承载。移动客户端的设备绑定、权限引导和家长入口使用原生／React Native 界面。

题库后台保留 ASP.NET Core 方案；SEB Server 不是现成题库，不引入其考试管理体系。题源免费额度导入、公开采集、教材筛选和本地题库积累沿用第 12 节，题源 Key 只由题库后台使用，不放入任何客户端安装包。

### 为什么移动模块仍需要修改

已读取 `expo-app-blocker@0.1.77` 的发布包原生源码，而非仅依据项目简介选型：

- iOS 现有授权写死为 `.individual`，个人可以撤销、删除，不能作为本产品儿童家长控制模式的默认授权；需支持 `.child` 并走家长授权。
- 已有使用额度与系统阈值机制可以复用，但初次配置时发放第一轮额度、答题后重新发放、重开 App 不重置，都需要本产品的周期状态约束。
- 现有 iOS 实现在解除屏蔽后才注册监控，注册失败仅记录错误；本产品必须改为监控成功建立后才解除屏蔽，失败时保留原限制并显示可恢复状态。
- 现有 iOS 监控结束于当天 23:59:59，另有日切清除额度逻辑。需处理不足 15 分钟的监控窗口、跨日剩余额度及未解锁状态，不能照抄为可靠的五分钟循环。
- Android 已有前台应用识别及累计使用量逻辑；本次原有经过时间模式需接入原生计时，明确与 iOS 使用量模式的区别，不能依赖 JavaScript 定时器冒充后台限制。

### 许可证和构建约束

- Windows 的 MPL-2.0 覆盖文件分发义务及第三方声明照常保留；移动模块保留 MIT 声明。若采用其他候选的代码，再按该代码实际许可证处理。
- Windows 自编译、原生完整性组件及自己的签名需要验证；不继承上游官方签名。
- Expo 模块含 Kotlin／Swift 及 iOS 扩展，不能使用 Expo Go 代替真实开发构建。
- iOS 需要可用的 Apple 开发签名、Family Controls capability 和 App Group。正式分发需核对主 App 与各扩展的分发授权；本机 Windows 环境不能替代 macOS／Xcode 的 iOS 编译签名环境。

## 3. 各平台能力边界

### Windows 专业版／家庭版

本产品是应用控制的答题锁定界面，与 `Win+L` 调用的 Windows 原生锁屏不同。不能在原生安全桌面上直接叠加普通网页完成答题解锁。

专业版／家庭版上的验收目标是：限制普通使用者的误退和常见绕过操作，而不是抵抗拥有管理员权限、系统恢复环境或物理控制权的人。

| 操作 | 计划处理 | 能力边界 |
| --- | --- | --- |
| 普通关闭、`Alt+F4` | 沿用 SEB 拦截，未授权关闭不结束本轮 | 目标版本实测 |
| `Alt+Tab`、`Win+Tab`、开始菜单及运行入口 | 独立桌面配合现有拦截 | 不把置顶窗口作为唯一保护 |
| `Ctrl+Shift+Esc`／任务管理器结束进程 | 复用本地 Windows 服务施加的系统限制，检查目标版本是否生效 | 策略效果必须在 Home／Pro 分别实测 |
| `Ctrl+Alt+Del` | 允许 Windows 进入安全界面；复用已验证的策略限制其中相关功能 | 普通应用不能吞掉该安全注意序列 |
| 文本、中文输入法、鼠标、Tab、方向键、删除键 | 保留答题所需输入 | 不使用全局 `BlockInput` |
| 杀死答题进程／重启进程 | 服务保留当前周期，重新建立同一轮答题会话 | 守护恢复不等于系统级不可结束；恢复期间是否暴露桌面要实测 |
| 重启、注销、重新登录 | 持久化待锁状态，返回受管账号后恢复本轮 | 不能阻止硬关机或管理员维护 |

Microsoft 的 Keyboard Filter 支持企业版、教育版及 IoT Enterprise，不支持这里选择的专业版／家庭版。专业版虽然支持 Assigned Access，但其单应用 kiosk 形态主要面向 UWP 或 Edge，不能直接把任意 WPF 客户端作为等价替代；家庭版也不支持 Assigned Access。

如果“所有强制退出按键无效”还包括屏蔽 `Ctrl+Alt+Del` 本身，需要重新选择支持 Keyboard Filter 的 Windows 版本和设备管控方案，不能在 Home／Pro 上承诺该能力。首版不开发内核键盘驱动。

日常使用普通账号可提高限制效果；管理员账号保留维护能力。安装时需要验证独立管理员恢复路径，避免异常恢复与受管账号锁定相互阻塞。

### Android 个人手机／平板

采用家长授予的使用情况访问、前台服务和覆盖层权限，复用开源模块识别被限制应用并显示拦截界面。用户可正常操作题目、输入法和触摸屏，Home／返回手势本身不等于解锁；回到受限应用时仍须满足本轮解锁条件。

个人设备模式不能承诺不可撤销权限、不可强行停止或不可卸载，也不能把屏幕固定当作不可退出的 kiosk。真正的 Lock Task 依赖 DPC 的许可名单和相应设备管理条件，本次不要求孩子把日常手机改成专用受管设备。

Android 保留原先按经过时间到时的规则，但“到时限制应用”和“从后台强行打开答题窗口”分开验收。后台启动受系统限制，覆盖层授权、目标 SDK 和不同厂商电池策略都要实测；如果只能在孩子再次进入受限应用时展示拦截页，界面和设备状态要准确报告该行为。

### iOS／iPadOS 个人设备：已确认的替代流程

家长选择受限应用／类别 → 系统累计这些应用的前台使用时间 → 达到服务端设置的阈值后由系统扩展施加屏蔽 → 孩子进入答题 App → 答对或家长密码验证通过 → 恢复选定应用，重新开始下一轮使用额度。

- 使用 Family Sharing 中的儿童账号和家长批准的 `.child` 授权。Apple 文档说明这种授权可防止孩子删除家长控制 App、退出 iCloud；不能用 `.individual` 授权冒充同等保护。
- 屏蔽由 ManagedSettings／DeviceActivity 扩展执行，不能只监听主 App 存活时才运行的 JavaScript 回调。
- 系统 Shield 仅提供受约束的文案、图标和按钮配置，不是任意可交互页面。完整选择题、多选与输入题在本产品 App 内显示。
- 离开或关闭答题 App，不解除目标应用的屏蔽；不承诺锁住整个 iPhone、禁用系统 Home 手势或禁止所有系统操作。
- iOS 26.5 及以上可检测并使用 `ShieldActionResponse.openParentalControlsApp` 打开负责屏蔽的 App；较早版本保留手动打开 App 或可用通知入口，通知未授权也不能解除屏蔽。
- DeviceActivity 的监控窗口最短是 15 分钟，这不等于使用阈值最短 15 分钟。可以在合法窗口内设置五分钟使用阈值；不能简单创建一个五分钟监控窗口。
- 新额度应避免把解锁前的使用量重新计入。iOS 17.4 起提供 `includesPastActivity` 控制；目标最低系统版本、重置和跨日语义须在首阶段真机验证后定案，不静默更改为旧使用量计数。
- 系统阈值回调不作为秒级实时保证。应记录实际触发延迟，不能用“主 App 内五分钟倒计时运行正常”代替后台验收。

### 统一界面的能力表达

| 平台 | 计时口径 | 到时的主要效果 | 解锁入口 |
| --- | --- | --- | --- |
| Windows | 运行经过时间 | SEB 答题桌面 | 答对，或 `Ctrl+Q` 管理密码 |
| Android 个人设备 | 原有经过时间，原生服务负责 | 拦截选定应用，按系统能力展示答题入口 | 答对，或原生家长密码 |
| Android 电视：创维 75A4E | 原生经过时间，需确认 HDMI 状态下服务能持续运行 | 在接口允许时进入内置答题画面并限制切源；完成后恢复 HDMI | 遥控器答题或原生家长密码，切源及防绕过能力待实机验证 |
| iOS／iPadOS 个人设备 | 选定应用累计前台使用时间 | 系统屏蔽这些应用 | 在本产品 App 答对，或原生家长密码 |

服务端分别显示“锁定间隔”和“受限应用使用额度”，不得用相同文案掩盖两种计时口径。权限不足的设备显示实际状态，不显示为已经生效。

## 4. 推荐结构

```mermaid
flowchart LR
    Admin[管理后台：题库与间隔] --> API[题库与策略 API]
    API --> DB[(SQLite)]
    Import[免费题源导入任务] --> DB
    Service[Windows 服务：计时与授权] <-->|HTTPS：设备凭据| API
    Service <-->|现有本机通信扩展| Agent[用户会话助手]
    Agent --> Runtime[SEB Runtime / Client\n桌面锁定与恢复]
    Runtime --> Page[共享答题网页]
    Page <-->|仅本轮答题令牌| API
    Runtime <-->|密码验证与本轮授权| Service
    Mobile[Android / iOS：React Native 客户端] --> Page
    Mobile <-->|HTTPS：设备凭据| API
    Mobile <--> Native[开源限制模块：Kotlin / Swift]
    Native --> Restrict[Android 应用拦截 / iOS 系统屏蔽]
    TV[电视：Kotlin 与 WebView] --> Page
    TV <-->|HTTPS：设备凭据| API
    TV <--> Source[电视信号源控制：能力检测]
    Source --> HDMI[保存与恢复 HDMI 输入]
```

### Windows 客户端

1. **扩展现有 SEB Windows 服务**：拥有计时和状态的最终解释权，获取服务端间隔，保存周期状态，确认答题结果或管理密码，监控会话助手。优先复用一个服务，不新增互相守护的多个服务。
2. **增加用户会话助手**：在目标用户会话中运行，接收服务指令并启动 SEB Runtime；维护进程状态，回报桌面恢复完成。助手不拥有重置计时或宣布答题成功的权限。
3. **复用 SEB Runtime／Client**：每次到时建立锁定会话；答对或密码验证通过后，沿用上游会话结束和配置恢复流程返回原桌面。
4. **复用现有浏览器**：加载唯一受允许的答题站点，隐藏地址栏及非必要导航；关闭下载、外部协议启动、开发者工具、任意配置重载和通用 Quit URL 等本业务不需要的出口。

服务位于 Session 0，不能直接显示交互窗口。用户会话助手和 SEB UI 均使用目标用户身份运行，不能把高权限服务界面放到交互桌面。会话启动和本机通信沿用 Windows 支持的机制并校验访问权限。

独立桌面优先使用上游 `CreateNewDesktop`。如果中文输入法或所需输入能力不能满足要求，再评估上游已有的 `DisableExplorerShell` 模式，并重新验收限制及恢复效果，不默默退化成普通全屏窗口。上游文档已说明 Windows 屏幕键盘不兼容 `CreateNewDesktop`，触屏键盘如需支持应使用其适配模式并单独验收。

### Android／iOS 移动客户端

采用 React Native／Expo，固定并 fork 已核对的 `expo-app-blocker` 基线。统一设备绑定、策略同步、答题 WebView 和家长入口；具体限制继续由模块中的 Android 原生服务及 iOS 系统扩展执行。

首次配置由家长授予系统权限和选择受限应用。iOS 的应用选择令牌是不透明的系统对象，在 App Group 内管理，后台保存本地选择集的标识与状态，不把它当成通用应用包名，也不假定能跨设备复用。

原生部分拥有周期状态和施加／解除限制的权限。网页的答对提示或 WebView 消息只触发核对，原生客户端仍需通过自建服务端确认当前设备、当前周期的通过结果。重开 React Native 页面不得重新发放使用额度。

“家长解锁”使用独立于网页的原生密码界面，保证题库服务器不可访问时仍有本地解锁入口。移动端支持触摸、系统键盘、中文输入及外接键盘，限制其他应用不依赖禁用输入。

### Android 电视客户端

电视使用独立 APK 和原生后台计时；WebView 加载共享答题页。仅增加当前电视场景需要的信号源控制与恢复逻辑，具体权限和固件入口由最小探测程序确认。型号相同不代表不同固件具备相同接口。

到时后先记录恢复目标，确认状态持久化，再请求显示答题界面；答题成功后恢复已保存目标，并确认切源结果后开始下一轮。遥控器切源键、实体按键和 HDMI-CEC 都属于防绕过验证范围，不能仅处理 Activity 的返回键。

创维 75A4E 的设备条件、可用路径、失败处理和首轮验收详见第 13 节。未通过真机检测前，不将该型号显示为已支持自动切源锁定。

### 服务端

首版建议 ASP.NET Core 10、Razor Pages 管理页面、EF Core 和 SQLite。单实例即可运行，不引入消息队列、推送框架或额外前端运行时；如果实施前发现已有可用题库后台，则优先接入既有接口。

后台只覆盖当前需要的功能：

- 管理员登录，管理题集及单选、多选、短文本题。
- 管理题干、选项、正确答案／可接受答案、启用状态。
- 按科目、年级、上下册、教材修订版、单元和具体课选择出题范围，支持多课和多题型混合；判断题使用两选项形式，口算使用确定答案的输入题形式。
- 导入免费题源与公开练习，核对题目及答案后发布；锁定时从自建题库出题，不实时依赖外部取题 API。
- 将题集及锁定间隔分配给设备。
- 按平台记录限制模式、计时口径、受限应用选择版本、权限状态与最后同步时间，拒绝下发设备不支持的限制方式。
- Android 电视另记录设备类别、信号源控制能力和恢复状态；“可恢复指定 HDMI”与“可读取并恢复当前 HDMI”分开表示，后台不通过下发固定键码冒充通用切源接口。
- 查看配置是否已同步，以及基本答题／密码解锁事件，便于定位问题。

设备通过管理员生成的注册码登记并取得设备凭据。Windows 由本地服务保管设备凭据，移动端由原生客户端保管；网页只取得本轮的答题权限。题源 Key 留在题库后台，三个平台都不直连题源。

Windows 服务可以持续轮询；Android 同步受后台运行状态约束；iOS 不承诺每 60 秒在后台拉取新配置。移动端在配置、回到前台及适用的系统回调时同步，原生限制使用最后有效策略，后台以实际确认的策略版本显示同步结果。

## 5. 状态与计时规则

```mermaid
stateDiagram-v2
    [*] --> NotReady
    NotReady --> Counting: 登记、权限与第一轮额度就绪
    Counting --> EnteringLock: 达到本平台计时阈值
    EnteringLock --> Locked: 桌面锁定或应用限制生效
    Locked --> Locked: 答错，更换题目
    Locked --> Password: Windows 快捷键或移动端家长入口
    Password --> Locked: 取消或密码错误
    Password --> Restoring: 原生组件验证密码正确
    Locked --> Restoring: 原生组件确认服务端判题通过
    Restoring --> Counting: 恢复完成且新周期监控建立
    Restoring --> SourceRestorePending: 电视已授权但恢复 HDMI 失败
    SourceRestorePending --> Restoring: 重试恢复信号源
    EnteringLock --> Recovering: 启动失败
    Locked --> Recovering: 进程异常退出
    Recovering --> EnteringLock: 恢复同一周期，不清零
```

Windows 服务／移动原生组件保存至少这些字段：`cycleId`、`phase`、`policyVersion`、`clockKind`、`limitSeconds`、`remainingSeconds`、`lockSessionId`、`pendingUnlockReason`，以及本平台恢复计时所需的锚点或系统监控标识。`clockKind` 区分 `elapsed_interval` 和 `selected_app_usage`；服务端不能直接把两者的计数值互换。

- Windows 使用 `QueryUnbiasedInterruptTime` 等合适的单调计时源；Android 的运行经过时间使用合适的系统时钟，并明确休眠和屏幕关闭行为；iOS 使用系统前台使用量阈值。三个平台都不能只靠界面上的定时器，也不能把用户调整日期作为延长额度的方法。
- Windows／Android 重启原生组件时恢复持久化状态，不直接创建新周期；iOS 主 App 再次打开时读取系统监控与 App Group 的已有周期，不重新发放额度。
- 第一轮额度在家长完成登记、应用选择和权限配置后发放。之后只有本轮题目通过或家长密码解锁才能创建下一轮；每次进入 App 都调用 `temporaryUnlock` 是不合格实现。
- 电视每个周期只在进入答题前保存一次来源快照；锁定期间反复进入界面、收到切源事件或服务重启，都不能把快照覆盖为本产品 App 或另一个输入源。未能恢复来源时进入“已解锁、待恢复信号源”，保留通过结果，不要求再次答题。
- iOS 在解除屏蔽前先成功建立下一轮使用监控，再完成状态迁移；监控注册失败不能被吞掉后继续放行。使用持久化阶段和幂等周期 ID 处理 App／扩展之间的中断，失败时保留限制及家长恢复入口。
- iOS 跨日、监控结束、重启、系统升级后的余额和屏蔽恢复必须单独验收。先修正上游“当天到期就清除额度”的既有行为，不能无条件把日切视为完成了答题，也不在午夜重复发放新一轮。
- 管理员强制关机可能损失最后一小段尚未写入的计时；首版不以抵抗管理员或物理重启为验收目标，但已持久化的锁定状态必须恢复。
- 锁定期间不启动下一轮倒计时。Windows 在原桌面及系统配置恢复后开始下一轮；Android 在原生限制解除且计时建立后开始下一轮；iOS 在监控就绪后恢复选定应用并重新累计它们的使用量。
- Android 电视在原 HDMI 恢复并确认后开始下一轮。待机、重启和 HDMI 模式可能影响后台服务，必须验证并恢复周期，不能因回到系统桌面而清零。
- 后台拉取配置、页面刷新、重复提交、关闭密码框、UI 或服务重启均不创建新周期。
- 服务端间隔更新只在下一周期生效；服务端暂停发布题目时，当前锁定会话仍使用固定的题库版本，避免正在答题时失效。
- 首次登记或初次配置尚未完成时显示未就绪状态，避免在没有有效题库和管理密码的情况下启动锁定。

## 6. 答题与密码解锁

### 答题

题型首版为 `single_choice`、`multiple_choice`、`short_text`。

- 单选按正确选项 ID 判断；多选要求选项集合完全相等。
- 短文本题由后台提供可接受答案及有限的规范化规则，例如首尾空白、大小写和全半角；不以未定义的模糊判断作为解锁条件。
- 浏览器获取的题目不包含正确答案。服务端负责出题、判题和决定是否通过。
- 错误答案提交后记录本次结果，选择不同于上一题的下一题并清空输入。题集至少有两道有效题，才能严格满足“答错换题”；后台发布时校验。
- 提交携带题目分配 ID 和唯一请求 ID。重复请求返回原结果，过期题目的提交不能替换当前题目或重复解锁。
- 服务端保存本轮通过状态。Windows 服务或移动原生客户端用设备凭据查询当前 `lockSessionId` 和 `cycleId` 的结果，通过后发出本轮解锁授权。
- 页面中的“通过”文字、JavaScript 回调、跳转到固定网址或客户端进程退出，均不能单独作为解锁依据。

Windows 正常状态可按 60 秒轮询配置；所有平台在答题界面活动期间可按约 1 秒查询本轮结果。移动端后台由原生限制组件独立工作，不依赖这一轮询维持屏蔽。首版无需 WebSocket，正确结果只有一份，重试复用同一周期。

### 密码

- Windows 复用上游 `Ctrl+Q` 和密码对话框；移动端使用原生家长入口。验证通过后解除本轮限制，而非永久关闭后台监控。
- 管理密码分别由 Windows 服务或移动原生组件验证，使用成熟的带盐密码哈希；不放在命令行、日志或答题网页中。
- Windows 本地密码材料按既有权限方案保存，移动端按平台存储方案保存。这些解锁凭据与用户要求明文保存的题源取题 Key 是不同对象，题源 Key 不分发给客户端。
- 密码错误实施持久化的尝试次数与短时冷却，取消后仍可以答题；不能靠重开密码框清除限制。
- 密码解锁不依赖题库服务在线。后台管理员账号与本地管理密码分开使用。
- 管理员维护停止和卸载属于明确的管理操作，执行系统配置恢复；普通解锁不会停止后台服务。

### 必须封住的退出路径

Windows 的 SEB Quit URL 可以绕过退出密码，因此本产品不把它当作答对后退出的协议。移动端网页消息、深链接和通知仅允许打开答题或家长界面，不允许直接调用解除屏蔽。所有本轮结束操作汇聚到原生授权判断。

SEB 的异常恢复机制会尝试恢复系统配置。这属于恢复动作，不能视为答题成功。服务必须区分授权解锁、管理员维护停止和异常退出：异常退出继续保持同一周期的待锁状态，在恢复一致状态后重新建立答题会话；连续无法恢复时记录故障并通过已验证的管理员路径维护，不能循环创建不可恢复的黑屏。

移动端回到主页、退出答题页面、React Native 进程重建均不能清空未完成周期。Android 强行停止或撤销权限属于个人设备上已知的保护边界，必须准确报告；iOS 依靠儿童授权和原生系统扩展维持目标应用限制，不把“主 App 不可退出”当作验收条件。

## 7. 数据与接口契约

### 最小数据

| 对象 | 必要内容 |
| --- | --- |
| 设备 | ID、平台、设备类别及系统版本、登记凭据摘要、限制能力与授权状态、本地应用选择集版本、电视切源能力、最近在线及同步时间 |
| 策略 | 版本、设备 ID、计时口径、阈值秒数、题集及题库版本、选题规则 |
| 题目 | ID、题型、题干、选项、服务端答案、启用状态、科目及教材课次标签、来源与审核状态 |
| 锁定会话 | ID、设备 ID、周期 ID、策略版本、状态、当前题目分配 ID |
| 提交记录 | 请求 ID、题目分配 ID、答案、判题结果、时间 |
| 完成事件 | 周期 ID、解锁原因、原生限制恢复／新监控建立结果及完成时间 |
| 电视本机恢复状态 | 周期 ID、来源类型、实际 inputId 或明确配置的恢复目标、来源获取方式、捕获时间、恢复阶段及错误 |

### 接口草案

| 接口 | 调用者 | 职责 |
| --- | --- | --- |
| `POST /api/device/register` | Windows 服务／移动原生客户端 | 登记设备及平台能力，取得设备身份 |
| `GET /api/device/policy` | Windows 服务／移动原生客户端 | 获取适合本平台的计时口径、阈值和题库版本 |
| `POST /api/device/lock-sessions` | Windows 服务／移动原生客户端 | 用周期 ID 幂等创建本轮会话，取得限于本轮的答题地址 |
| `GET /api/device/lock-sessions/{id}` | Windows 服务／移动原生客户端 | 查询本轮是否已由服务端判题通过 |
| `GET /play/{token}` | Windows CEF／移动 WebView | 显示共享答题页面，令牌仅允许参与本轮答题 |
| `GET /api/quiz/current` | 答题页面 | 获取本轮当前题目的公开内容 |
| `POST /api/quiz/answers` | 答题页面 | 提交答案和请求 ID，返回错误及下一题，或已通过状态 |
| `POST /api/device/lock-sessions/{id}/complete` | Windows 服务／移动原生客户端 | 幂等确认本平台恢复和新周期监控建立的结果 |

所有设备接口校验设备身份和所属会话；页面令牌不能调用设备或管理接口。答题地址使用短期、限用途令牌，日志不得记录可用令牌。正常访问使用 HTTPS 和有效证书验证。

Windows 本机通信复用现有 `Communication` 模块；移动端使用受限的原生模块桥接，网页只允许访问本产品的答题来源。两者均不接受 UI 发来的 `passed=true` 或“进程已退出所以解锁”之类结论。

## 8. 计划接入的代码位置

后续实施将 Windows SEB fork 放在 `client` 下，React Native／Expo 移动项目放在 `mobile` 下，后台仍放在 `server/QuizLock.Server` 下。以下是实施定位，不是本轮已经创建的源码文件；最终实际改动清单由实施结果生成。

Android 电视的 Kotlin 薄客户端放在 `tv-client` 下，复用相同后台和答题页；系统接口层只按已确认机型实现，不预建通用厂商插件体系。

| 位置 | 计划职责 |
| --- | --- |
| `client/SafeExamBrowser.Service/Service.cs` | 将调度生命周期、用户会话变化接入现有服务 |
| `client/SafeExamBrowser.Service/CompositionRoot.cs` | 装配调度、持久化、设备 API 与本机授权组件 |
| `client/SafeExamBrowser.Service/ServiceController.cs` | 协调原有锁定会话与计时；区分合法结束和异常退出 |
| `client/SafeExamBrowser.Service/Scheduling/IntervalScheduler.cs` | 新增周期状态机和计时逻辑 |
| `client/SafeExamBrowser.Service/Scheduling/CycleStateStore.cs` | 新增原子持久化及重启恢复 |
| `client/SafeExamBrowser.Service/Quiz/QuizApiClient.cs` | 新增策略拉取、锁定会话、判题结果查询及完成事件 |
| `client/SafeExamBrowser.Service/Quiz/ManagementUnlockVerifier.cs` | 新增本地管理密码验证与尝试限制 |
| `client/QuizLock.Agent/QuizLock.Agent.csproj` | 新增用户会话助手项目，沿用客户端运行时版本 |
| `client/QuizLock.Agent/Program.cs` | 用户会话连接、受控启动 SEB、异常检测与恢复确认 |
| `client/SafeExamBrowser.Runtime/Operations/Session/KioskModeOperation.cs` | 优先复用；只在实测表明确需调整桌面进入／恢复时修改 |
| `client/SafeExamBrowser.Client/Responsibilities/ShellResponsibility.cs` | 复用密码对话框，连接本地 Windows 服务的解锁授权 |
| `client/SafeExamBrowser.Client/Responsibilities/BrowserResponsibility.cs` | 限制浏览器直接终止、配置重载等出口 |
| `client/SafeExamBrowser.Communication.Contracts/Hosts/IServiceHost.cs` | 增加本机授权和周期消息契约；复用相应代理与宿主实现 |
| `client/SafeExamBrowser.Runtime/Responsibilities/SessionResponsibility.cs` | 将正常桌面恢复结果纳入本轮完成确认 |
| `client/SafeExamBrowser.Monitoring/Keyboard/KeyboardInterceptor.cs` | 优先仅通过现有设置复用；输入兼容性缺陷才改源码 |
| `client/Setup` | 在已有安装工程中接入服务、助手、权限与恢复；实施时展开实际文件清单 |
| `mobile/package.json` | React Native／Expo 依赖及本地限制模块 fork 的固定引用 |
| `mobile/app.config.ts` | 移动应用标识、原生权限、iOS App Group 与扩展配置 |
| `mobile/App.tsx` | 移动端设备配置及页面入口，不拥有后台计时最终状态 |
| `mobile/src/screens/QuizScreen.tsx` | 加载共享答题页，核对周期结果后请求原生组件处理 |
| `mobile/src/screens/ParentUnlockScreen.tsx` | 可离线使用的原生家长密码入口 |
| `mobile/src/restrictions/RestrictionController.ts` | 本产品策略同步与原生周期操作，限制重复发放额度 |
| `mobile/modules/expo-app-blocker/ios/ExpoAppBlockerModule.swift` | 儿童授权、周期持久化、先建立监控再解除屏蔽，以及新额度计数 |
| `mobile/modules/expo-app-blocker/targets/DeviceActivityMonitor/DeviceActivityMonitor.swift` | 主 App 不运行时的阈值屏蔽、跨日及恢复处理 |
| `mobile/modules/expo-app-blocker/targets/ShieldAction/ShieldActionExtension.swift` | 按系统版本提供打开答题 App 的入口，入口本身不能解除屏蔽 |
| `mobile/modules/expo-app-blocker/targets/ShieldConfiguration/ShieldConfigurationExtension.swift` | 系统屏蔽页的准确状态文案及按钮配置 |
| `mobile/modules/expo-app-blocker/android/src/main/java/expo/modules/appblocker/AppBlockerService.kt` | Android 原生经过时间计时、应用识别和拦截，不依赖 JS 进程 |
| `mobile/modules/expo-app-blocker/android/src/main/java/expo/modules/appblocker/TemporaryUnlockController.kt` | 对齐周期授权和额度持久化，禁止重开界面重置额度 |
| `tv-client/app/src/main/AndroidManifest.xml` | 电视启动入口、非触屏声明及实际需要且可授予的权限 |
| `tv-client/app/src/main/java/com/quizlock/tv/MainActivity.kt` | 遥控器可操作的答题 WebView、家长入口及前台状态 |
| `tv-client/app/src/main/java/com/quizlock/tv/TvRestrictionService.kt` | HDMI 状态下的原生计时、周期控制、恢复与结果确认 |
| `tv-client/app/src/main/java/com/quizlock/tv/SignalSourceController.kt` | 当前固件可用的公开切源入口和明确配置的 HDMI 恢复路径 |
| `tv-client/app/src/main/java/com/quizlock/tv/TvCycleStore.kt` | 周期、一次性来源快照、解锁授权及恢复阶段持久化 |
| `tv-client/app/src/main/java/com/quizlock/tv/TvCompatibilityProbe.kt` | 最小能力检测及不含凭据的兼容性报告 |
| `server/QuizLock.Server/QuizLock.Server.csproj` | 独立后台项目 |
| `server/QuizLock.Server/Program.cs` | 注册认证、管理页面、设备 API 和数据库 |
| `server/QuizLock.Server/Data/QuizDbContext.cs` | 设备、策略、题目和会话持久化 |
| `server/QuizLock.Server/Services/QuizSessionService.cs` | 抽题、判题、幂等提交和会话通过状态 |
| `server/QuizLock.Server/Pages/Play.cshtml` | 三个平台共用的响应式答题页面 |

管理页面、迁移、测试、解决方案与项目引用等配套文件在对应实施任务中落定，不提前穷举尚未确定的框架生成文件。不为接入本业务顺带删除上游其他平台或无关功能。

## 9. 按可验收成果实施

### 阶段一：优先验证移动系统限制，再确认各端底座

依赖：Android 真机、儿童账号及家庭共享条件下的 iPhone／iPad、可用 macOS／Xcode 与开发签名，以及 Windows 测试环境。

工作：

1. iOS 使用原生系统扩展验证：主 App 退出后仍能按五分钟使用阈值屏蔽，答题模拟通过后重新累计，重复打开 App 不清零。
2. 验证 `.child` 家长授权、iOS 26.5 打开 App 的能力检测、旧版本手动入口、15 分钟窗口限制和跨日行为。
3. Android 验证个人设备上的使用情况／覆盖层权限、原生计时、后台启动限制以及实际机型电池策略；记录强行停止／撤销权限的真实边界。
4. Windows 固定 SEB 标签并自编译，验证独立桌面、密码退出、输入法、多屏和恢复路径。
5. 创维 75A4E 先确认可安装 APK，再验证 HDMI 下后台运行、公开输入源枚举、指定源恢复和遥控器／CEC 防绕过。ADB 仅在设备允许时用于辅助诊断，不作为普通 APK 获得系统签名权限的手段。

完成条件：每个平台的可用模式、最低版本、授权条件和恢复步骤明确。未通过的能力不进入后台的“已支持”列表；不以主 App 前台演示代替系统后台验证。

### 阶段二：跑通共用题库与答题流程

依赖：阶段一确认可用的客户端方向。

工作：实现最小题库后台、科目／教材／课次目录、共享答题页、设备登记与周期接口；完成一批真实题目的导入、判题、答错换题及原生授权结果查询。题源每日免费额度积累按第 12 节接入。

完成条件：同一批题在 Windows CEF、Android WebView 和 iOS WKWebView 中都能正常显示、输入和判题，题源 Key 仅在后台，页面没有设备级解锁权限。

### 阶段三：实现 Windows 与 Android 最小循环

依赖：阶段二通过。

工作：按 300 秒经过时间规则接入原生周期，答对／家长密码解除本轮后重新计时，完成 Windows 恢复和 Android 应用拦截。

电视子任务以阶段一的切源检测通过为前提，接入“保存 HDMI 来源→显示答题→授权→恢复 HDMI”的最小循环；未通过时保持该型号不支持的准确状态，不把覆盖窗口作为替代验收。

完成条件：重复周期正常；后台更新策略在下一轮生效；关闭界面不重置周期；Windows 原桌面正常恢复，Android 不依赖 JS 定时器维持限制。

### 阶段四：完成 iOS 使用量循环及三端异常恢复

依赖：阶段一的 iOS 真机验证和阶段二的共用服务。

工作：移动客户端接入儿童授权、选择集、系统扩展、周期确认和家长入口；修正模块的监控失败放行、跨日及重开 App 行为；所有平台验证离线密码、旧周期重放、升级与重启。

完成条件：iOS 每轮按选定应用累计使用量触发屏蔽，退出答题 App 不解锁，答对后在监控建立成功后恢复；三端均不能通过重复回调获得多份额度。iOS 可与 Windows／Android 各自独立验收，不虚构统一秒级计时保证。

### 阶段五：分别形成可部署产物

依赖：各平台核心循环及恢复通过；iOS 正式分发还依赖相应资质与签名。

工作：交付 Windows 安装包、Android APK、按已确认方式签名的 iOS 产物、后台部署方法、第三方许可证和完整实际改动清单。验证安装、升级和家长授权移除后的状态。

完成条件：设备和后台明确显示授权及同步状态，升级不重置未完成周期；正常解除本产品限制时不覆盖其他家长控制或系统策略。

## 10. 必要验证与验收用例

对计时状态机、判题、幂等提交和解锁授权编写必要测试；Windows、Android、iOS 的系统限制分别在真实目标设备验收。模拟器／虚拟机用于接口和状态验证，不能替代 iOS Screen Time 或实际手机的后台运行验收。

| 场景 | 预期结果 |
| --- | --- |
| 配置阈值 300 秒，首次运行 | Windows／Android 按经过时间，iOS 按所选应用使用量累计；记录各自触发延迟 |
| 被限制后答对 | 本平台恢复及监控建立后开始完整新一轮，答题时间不抵扣下一轮 |
| 答错选择题／输入题 | 保持锁定，下一题与上一题不同，输入清空 |
| 中文、英文、数字、标点、退格与输入法选词 | 可以正常完成题目，不触发退出 |
| Windows 快捷键／移动家长入口，密码错误或取消 | 保持本轮限制，不重新发放额度 |
| 家长密码正确 | 原生组件解除本轮，恢复后重新计时或累计 |
| 普通关闭、切换应用、任务管理器快捷键 | 达到目标 Home／Pro 环境记录的限制效果；无未经授权的新周期 |
| `Ctrl+Alt+Del` | 允许 Windows 安全界面出现；返回会话后仍需完成本轮；记录可用菜单与策略实际效果 |
| 多显示器、分辨率变化、热插拔 | 不暴露可操作的原桌面区域，答题和密码窗口始终可见 |
| 杀死 SEB／助手，或重启服务 | 恢复同一周期，不重新获得完整自由使用时间；记录恢复时的桌面暴露窗口 |
| 调整系统日期／时间 | 不延长本轮运行计时，不解除锁定 |
| 睡眠／休眠后恢复 | 剩余时间符合既定规则；待锁状态不丢失 |
| 锁定时断网或服务端不可用 | 界面提示连接异常并重试，密码仍可解锁，不因请求失败自动放行 |
| 重复提交正确答案／旧轮通过结果 | 只完成对应周期一次，不能重置正在进行的新周期 |
| 服务端更新间隔或题库 | 当前轮稳定，下一轮使用已成功同步的新版本 |
| 正常退出、异常恢复、维护停止、卸载 | 本产品施加的系统限制按备份还原，已有管理员策略不被覆盖 |
| iOS 使用其他未限制应用或熄屏 | 不继续消耗本轮受限应用使用额度；切回后继续累计 |
| iOS 答题 App 被划掉、JS 不运行 | 原生阈值屏蔽仍按已注册监控工作；重新进入不清零 |
| iOS 五分钟阈值、监控窗口少于十五分钟、注册失败 | 合法窗口内可以设置五分钟阈值；非法窗口和注册失败不能先放行 |
| iOS 新额度包含旧使用量、重复解锁回调 | 不提前用完新额度，也不重复增加额度 |
| iOS 午夜、重启、系统升级 | 不把未完成答题视为成功，不重复发放新周期；实际余额规则经真机确认 |
| iOS 儿童授权、个人授权、权限拒绝 | 儿童模式必须完成家长授权；不把可撤销个人授权显示为同等保护 |
| iOS 26.5 与较早系统的屏蔽页入口 | 按能力打开答题 App 或保留手动入口，点击入口本身不解除屏蔽 |
| Android 前台服务、权限撤销、强行停止、省电策略 | 已授权时按实际机型维持拦截；失去能力时准确报告，不宣称整机不可退出 |
| 三端输入题、触摸键盘、横竖屏与较小屏幕 | 可看清并提交题目，键盘不遮住提交和家长入口 |
| iOS 长期后台时服务端修改策略 | 不承诺实时拉取；下一次有效同步显示确认版本，原限制按缓存继续 |
| 创维 75A4E 正在播放 HDMI，达到间隔 | 原生计时仍有效，切到可见且可操作的答题界面，记录是否仍有外部音视频泄漏 |
| 电视答错／取消家长密码 | 保持答题限制，不恢复 HDMI |
| 电视答对或家长密码正确 | 恢复锁定前的 HDMI，恢复确认后重新计时 |
| 锁定期间遥控器信号源键、Home、实体键及 CEC 自动切源 | 不能直接恢复外部内容；若可绕过，明确判定未满足可靠锁定 |
| 锁定前从 HDMI1 改看 HDMI2，锁定期间再次切源 | 能自动捕获时恢复 HDMI2，锁定中的切源事件不覆盖原快照；指定源模式则准确显示其固定恢复目标 |
| HDMI 拔出、外接设备关机或恢复命令失败 | 保留本轮解锁结果，提示无信号或重试恢复，不随机切到其他端口 |
| 电视待机、断电重启、HDMI 模式限制后台 | 已持久化的未完成周期不丢失；记录该固件是否仍可达到限制要求 |
| 电视遥控器、输入法和外接键鼠 | 方向键能选题并提交，输入题可通过电视输入法或接在电视上的键鼠操作 |

## 11. 调查依据与仍需实测的事项

已完成的只读核对：

- 当前项目没有已有客户端／服务端源码；本次更新规划，没有修改既有日常文档或已保存的题源 Key。
- 已查询 SEB、Stretchly、Workrave 的仓库元数据、发行信息及许可证；已读取 SEB 关键源码与官方手册。
- SEB 源码确认存在 `CreateNewDesktop`、`DisableExplorerShell`、键盘拦截、`Ctrl+Q`、密码退出及任务管理器策略配置。
- SEB 源码及手册确认 Quit URL 是独立于用户密码退出的通道，实施时必须处理。
- 已核对 Microsoft 关于 Keyboard Filter、Assigned Access、Shell Launcher 和服务交互会话的说明。
- 已核对 Android 官方的 Lock Task 与后台启动限制，确认普通个人设备不能把屏幕固定视为不可退出的 kiosk。
- 已读取 Apple FamilyControls、儿童与个人授权区别、DeviceActivity 前台使用量、15 分钟监控窗口下限，以及 iOS 26.5 的打开家长控制 App 响应。
- 已从 npm 发布包读取 `expo-app-blocker@0.1.77` 的 Swift／Kotlin 源码，确认双端原生实现、个人授权写死、使用额度持久化、监控失败处理及日切行为；没有安装或执行该模块。
- 已核对 TimeLimit 的 GPL-3.0 许可证及免费本地模式、`react-native-device-activity` 的 MIT 许可与系统扩展接口文档。
- 已读取 AOSP 的 `TvInputManager`、`TvContract`、`HdmiTvClient` 和权限清单，区分输入列表／连接状态与系统级当前播放输入、CEC 路由权限；已核对 Android 官方 TV 输入及遥控器硬件文档。
- 电视环境暂未验证：用户提供型号 75A4E 和无厂商授权条件，其余安装、调试和固件信息未知；当前工作环境未发现可直接调用的 adb，没有连接或操控这台电视。

必须在阶段一实测：Windows 自编译、签名、系统限制及输入恢复；Android 实际设备的原生计时、权限与后台存活；iOS 开发签名、家庭授权、主 App 退出后的五分钟阈值、重置、跨日及系统升级。最低系统版本和 iOS 分发资质尚待确认。当前没有构建、安装或运行三个平台的产品，也没有执行产品功能测试。

电视另需按第 13 节验证安装能力、HDMI 下后台计时、进出答题画面、来源恢复以及系统切源绕过。公开 API 或源码存在，不代表已验证创维 75A4E 的固件支持。

参考来源：

1. SEB `v3.10.3` 发布与运行依赖：<https://github.com/SafeExamBrowser/seb-win-refactoring/releases/tag/v3.10.3>
2. SEB 许可证：<https://github.com/SafeExamBrowser/seb-win-refactoring/blob/v3.10.3/LICENSE.txt>
3. SEB 桌面锁定源码：<https://github.com/SafeExamBrowser/seb-win-refactoring/blob/v3.10.3/SafeExamBrowser.Runtime/Operations/Session/KioskModeOperation.cs>
4. SEB 键盘拦截源码：<https://github.com/SafeExamBrowser/seb-win-refactoring/blob/v3.10.3/SafeExamBrowser.Monitoring/Keyboard/KeyboardInterceptor.cs>
5. SEB 密码退出源码：<https://github.com/SafeExamBrowser/seb-win-refactoring/blob/v3.10.3/SafeExamBrowser.Client/Responsibilities/ShellResponsibility.cs>
6. SEB 任务管理器策略源码：<https://github.com/SafeExamBrowser/seb-win-refactoring/blob/v3.10.3/SafeExamBrowser.Lockdown/FeatureConfigurations/RegistryConfigurations/UserHive/TaskManagerConfiguration.cs>
7. SEB Quit URL 处理：<https://github.com/SafeExamBrowser/seb-win-refactoring/blob/v3.10.3/SafeExamBrowser.Browser/Handlers/RequestHandler.cs>
8. SEB 官方手册：<https://safeexambrowser.org/windows/win_usermanual_en.html>
9. SEB Server 的定位：<https://github.com/SafeExamBrowser/seb-server>
10. Keyboard Filter 版本及限制：<https://learn.microsoft.com/en-us/windows/configuration/keyboard-filter/>
11. Assigned Access 版本及形态：<https://learn.microsoft.com/en-us/windows/configuration/assigned-access/overview>
12. Shell Launcher 版本及限制：<https://learn.microsoft.com/en-us/windows/configuration/shell-launcher/>
13. Windows 服务与用户交互会话：<https://learn.microsoft.com/en-us/windows/win32/services/interactive-services>
14. 低级键盘钩子的超时与移除行为：<https://learn.microsoft.com/en-us/windows/win32/winmsg/lowlevelkeyboardproc>
15. 移动开源模块：<https://github.com/eylonshm/expo-app-blocker>
16. 已读取的移动发布包：<https://registry.npmjs.org/expo-app-blocker/0.1.77>
17. iOS 接口备选：<https://github.com/kingstinct/react-native-device-activity>
18. TimeLimit 代码与许可证：<https://codeberg.org/timelimit/timelimit-android>；<https://timelimit.io/en/>
19. Android Lock Task：<https://developer.android.google.cn/work/dpc/dedicated-devices/lock-task-mode?hl=zh-cn>
20. Android 后台启动约束：<https://developer.android.google.cn/guide/components/activities/background-starts?hl=zh-cn>
21. Apple Family Controls：<https://developer.apple.com/documentation/familycontrols>
22. Apple 儿童／个人授权：<https://developer.apple.com/documentation/familycontrols/authorizationcenter/requestauthorization(for:)>
23. Apple 使用量事件：<https://developer.apple.com/documentation/deviceactivity/deviceactivityevent>
24. Apple 最短监控窗口：<https://developer.apple.com/documentation/deviceactivity/deviceactivitycenter/monitoringerror/intervaltooshort>
25. Apple 新额度是否累计过去使用量：<https://developer.apple.com/documentation/deviceactivity/deviceactivityevent/init(applications:categories:webdomains:threshold:includespastactivity:)>
26. Apple iOS 26.5 打开家长控制 App：<https://developer.apple.com/documentation/managedsettings/shieldactionresponse/openparentalcontrolsapp>
27. Apple 系统屏蔽页配置范围：<https://developer.apple.com/documentation/managedsettingsui/shieldconfiguration>

## 12. 深圳 2026 年二年级题源调查与免费供题方案

本节记录后续澄清：用户指定深圳 2026 年教材，希望自由组合科目、课次及题型，并要求收费 API 改用自行采集。调查日期为 2026-11-03。

### 12.1 调查结论及费用

本轮尚未确认一个可直接下载、完整覆盖深圳 2026 年二年级各科、已经按新版课次整理的免费开放数据包。可以采用“自建题库＋免费题源导入＋公开页面采集＋数学规则生成”。

| 来源 | 已核对的能力 | 费用及限制 | 本项目用途 |
| --- | --- | --- | --- |
| 题源 | 有公开 HTTP API，支持科目、二年级上下册、教材、章节、题型及可自动判题筛选 | 官网目前为游客 100 题／24 小时、注册默认 200 题／日；不是无限免费；取题额度和目录范围受账户规则限制 | 可选的免费补充来源，导入后本地复用，不作为锁定时的实时依赖 |
| 二一教育开放平台 | 正式文档包括科目→教材版本→册别→章节，以及题型、题目、答案和解析接口 | 需合作接入和认证；本轮未找到公开免费的 API 套餐或可直接确认的报价 | 不作为首版必须依赖，不购买其收费接口 |
| PrimarySchoolMathematics | 开源口算生成器，可限制数值、运算符、步数和带余数除法 | Apache-2.0，无按题 API 费用 | 复用适用的生成逻辑，补充二年级口算；需要自行映射到新版课次 |
| 免费公开练习页面 | 找到了可直接读取正文和参考答案的语文练习样例 | 不产生题库 API 调用费；需要逐页判断内容、答案完整性与教材匹配程度 | 采集、去重、审核后导入个人使用的题库 |

题源适配器源码是 MIT；这不等于题目数据也按 MIT 开放。它的官方说明支持本地存题，但题目内容和在线服务另有使用规则。使用免费服务时按实际额度取题，不通过更换身份绕过额度。

费用边界：上述方案可以不购买题库 API。自建后台运行在已有电脑上不需要另买题库服务；若另购云服务器，其托管费用单独计算。首版判题使用确定规则，不引入付费模型调用。

### 12.2 已实际查询到的教材与课次

“深圳 2026 年教材”不能仅保存为一个城市年份标签。应分别保存科目、年级、上下册、出版社／教材系列和修订版，具体目录以学校实际用书为准。当前时间对应秋季，可先建立二年级上册候选目录，同时保留上下册独立选择。

题源公开元数据接口已成功返回：

- 科目中包含语文、数学、英语、科学、道德与法治等。
- 年级包含二年级、二年级上、二年级下，外部 ID 分别为 `120`、`121`、`122`。
- 语文包含“人教部编2024”，数学包含“北师大版2024”；这些是题源的分类名称，不代表已经核实了学校当前使用的印次。
- 课次能够细化到课文或数学课时，不只到年级和单元。

| 科目 | 已查到的候选教材 | 实际返回的课次示例 | 使用判断 |
| --- | --- | --- | --- |
| 语文 | 人教部编2024，外部教材 ID `139` | 二上《1 小蝌蚪找妈妈》，课次 ID `196260`；《2 我是什么》《3 植物妈妈有办法》 | 可作为新版候选目录，导入时继续核对学校用书 |
| 数学 | 北师大版2024，外部教材 ID `143` | 二上“第一单元 100以内数加与减（二）”下《图书角》，课次 ID `197131`；另有《摘苹果》《借阅图书》等 | 已能按具体课时组织候选题源，不能混入旧版同名课的全部内容 |
| 英语 | 新版-牛津上海版（深圳用），外部教材 ID `43` | 二上仍列 `Unit 1 Good morning`、`Unit 2 I’m Danny` 等旧目录 | 不能直接认定为深圳 2026 新版配套题库 |

对英语进一步读取了教习网新版教材资源目录。其“沪教牛津版（六三制一起）二年级上册（新教材）”显示六个单元：

1. `What can you do with your five senses?`
2. `What do you like about your family?`
3. `What is your favourite toy?`
4. `What is around your home?`
5. `What do you like about farms?`
6. `How do people celebrate the Mid-Autumn Festival?`

这与题源的旧深圳版目录有实质差异。新版六三制、旧深圳版和五四制必须分开，不能因为都带“沪教／牛津／深圳”就自动合并。上述目录来自公开教学资源站，仍需与学校实际用书核对；本轮未取得深圳市教育部门覆盖 2026 年各校各科的统一完整选用清单。

此外，题源章节接口在请求二年级上时实际同时返回了 `grade_id=121` 和 `122` 的节点。接入时必须按节点的册次筛选，并核对返回数量是否达到 `limit`，不能把首批结果当成完整上册目录。

### 12.3 “自由组合”落到选题规则

管理页面的选择顺序为：

`科目 → 二年级 → 上册／下册 → 教材修订版 → 单元 → 具体课（可多选） → 题型（可多选）`

允许添加多个规则组，例如：

- 语文选择《小蝌蚪找妈妈》和《我是什么》，允许单选、判断、字词填空。
- 数学选择《图书角》和已学的乘法课，允许单选、口算填空。
- 英语选择核实后的新版单元，允许词义选择、词汇填空。

每个规则组绑定自己的科目及教材，不能把所有课次做成无归属的笛卡尔组合。首版按规则组等概率抽题；每轮仍按既有规则答对一题解锁，不因题型混合而自动改成整套试卷。

选题规则至少包含：`subject`、`grade`、`semester`、`textbookRevisionId`、`lessonIds`、`questionTypes`。外部题源 ID 与本地 ID 分开保存，题目只在确认教材／课次归属后进入已发布题池。

自动解锁先支持单选、多选、判断、明确答案的填空和口算。阅读／应用题仅使用可以确定判分的客观小题；作文、口语和开放性表达不直接用于自动解锁。多空题逐空保存答案，不把一段参考解析作为唯一字符串答案。

发布配置前显示各规则组的可用题量。没有题的科目／课次／题型应明确显示缺口，不悄悄扩大到其他课或其他年级；用于“答错换题”的可用题池至少要有两道不同题。

### 12.4 公开采集与本地生成的实施范围

采集在后台导入阶段运行，锁定客户端只访问自建后台：

`核对教材目录 → 定位公开练习页 → 提取题干／选项／答案 → 标注课次 → 去重与校验 → 管理员发布 → 锁定时抽题`

- 优先处理无需登录即可完整展示题目和答案的 HTML 页面。不完整的付费预览、需要验证码的内容换用其他来源，不作为正常采集入口。
- 每道题保留来源 URL、采集时间、原题标识或内容摘要及教材映射，避免重复采集后题目数虚增。
- 采集采用低频请求和已有页面缓存；先针对一个已验证来源完成最小导入，不建设通用采集插件平台。
- 题目与答案配对失败、选项重复、单选不唯一、图片缺失或课次归属不明的内容进入待核对区，不进入锁定题池。
- 只有图片／扫描件的题目需要额外转录与核对，不把未经确认的识别结果直接用于解锁。
- 数学运算题通过开源生成逻辑或确定规则生成，约束到选定课次的数值范围和运算能力，自动计算校验答案；不能仅设置“二年级”就生成尚未学到的运算。
- 采集到的旧年份练习可用于仍然匹配的知识点，但必须明确标注已核对的课次，不能批量改标题冒充 2026 新版配套资源。

已实际读取的公开样例：无忧考网《小学二年级语文〈小蝌蚪找妈妈〉原文、知识点及练习题》，页面显示日期为 2019-09-04，正文直接包含练习和参考答案，可验证 HTML 提取的可行性。该页较旧，只能作为采集样例及部分字词练习候选，不能代表已取得完整的新教材题库。

实施时在阶段二先完成科目／教材／课次目录和一个公开来源的小批导入，验证可筛选、可判题，再扩展英语新版题源和其他科目。免费 API 只承担后台补题，题量或网络不足不影响已有本地题池向三个平台供题。

### 12.5 本轮验证及剩余事项

已执行并观察到：

- 题源价格页及实时 onboarding 接口均显示游客 100 题／24 小时、注册默认 200 题／日。
- 成功读取科目、年级、语数英教材、章节及数学题型接口，确认上述目录与新旧版差异。
- 创建了一次匿名试用会话，首个指定课次取题请求发生读取超时，未取得可验证样题；未注册账号，也没有将试用令牌写入项目文件。
- 已读取二一正式 API 文档，确认其教材、册别、章节、题型、题干和答案契约；没有申请合作或购买服务。
- 已读取开源口算生成器说明和许可证元数据，以及一个公开练习页面的正文和参考答案；已读取新版英语目录页面。

剩余验证：学校实际教材册次与目录，按指定课次获取完整题目的成功率，免费来源各课的题量、答案质量及图片完整性。本轮交付的是题源调查和更新后的规划，尚未实现批量采集器、导入完整题库或运行题库后台。

本节来源：

1. 题源费用：<https://tizhuang.qcscience.cc/pricing>
2. 题源实时免费额度：<https://tizhuang.qcscience.cc/api/v1/agent/onboarding>
3. 题源 API 契约：<https://tizhuang.qcscience.cc/api/agent-openapi.json>
4. 题源适配器及内容使用边界：<https://github.com/weishao2/tizhuang-agent-skills>
5. 题源语文课次：<https://tizhuang.qcscience.cc/api/v1/meta/chapters?subject_id=1&edition_id=139&grade_id=121>
6. 题源数学课次：<https://tizhuang.qcscience.cc/api/v1/meta/chapters?subject_id=2&edition_id=143&grade_id=121>
7. 题源英语候选旧目录：<https://tizhuang.qcscience.cc/api/v1/meta/chapters?subject_id=3&edition_id=43&grade_id=121>
8. 二一题库开放能力：<https://dev.21cnjy.com/site/shiti>
9. 二一教材与章节接口：<https://dev.21cnjy.com/docs/api/common.html>
10. 二一题目与答案接口：<https://dev.21cnjy.com/docs/api/questions.html>
11. 开源数学口算生成器：<https://github.com/bosichong/PrimarySchoolMathematics>
12. 已读取的公开语文练习样例：<https://www.51test.net/show/9595480.html>
13. 新版英语目录对照：<https://www.51jiaoxi.com/albums-44125.html>

### 12.6 注册后每天利用免费额度积累题库

用户进一步明确：自行注册题源，注册后每天将可用免费额度用于丰富本地题库。该行为是后台导入，不改变锁定时由自建服务端供题的结构。

- 注册地址：<https://tizhuang.qcscience.cc/account?mode=register>。
- 账户与额度：<https://tizhuang.qcscience.cc/account>。
- 按用户最新要求，API Key 在 `C:\Users\admin\AppData\Local\QuizLock\secrets\tizhuang-api-key.txt` 中以 UTF-8 明文保存，文件权限限制为当前 Windows 用户和 SYSTEM。后续导入任务从该文件读取，不把 Key 写入源码、配置示例或请求日志。
- 在题库后台加入每日导入任务，默认按北京时间 09:00 触发；后台启动时补跑当天尚未完成的任务。执行前查询账户实时剩余额度，不把“每日 200”当成永远不变的硬编码，也不误用运行机器的本地日期判断服务端额度是否重置。
- 取题按单请求串行、分批进行；每批不超过接口上限或当前剩余额度。用户授权使用的是免费额度，额度耗尽即停，不自动购买额度或升级套餐。
- 先覆盖已核对教材的二年级目录，优先补充题量少、尚未覆盖的课；收集范围可覆盖整册，实际出题仍按管理员选择的科目和课次过滤。新版英语尚未匹配成功时不自动改取旧深圳版。
- 保存题干、题型、选项、标准答案、解析、图片及来源信息，保留外部 ID 和课次映射。按来源 ID／内容摘要去重，避免已有题目重复占用本地空间；在接口允许的范围内保存分页进度，减少次日重复取题。
- 列表已包含完整答案和解析时不再逐题调用详情；需要详情补全时，将该读取计入同一份剩余额度。200 题额度是服务端计费口径下的读取量，不承诺每天一定新增 200 道不同题。
- 每日记录实际消耗、候选题数、新增数、重复数、待核对数、失败数和剩余额度。有匹配题目时继续使用当天可用免费额度；网络失败稍后续跑，不重置进度。若指定新版范围没有题，则记录缺口，不能为了耗完额度抓取无关年级或错误教材。
- 导入任务采用单任务锁，避免后台重启或定时触发重叠时重复消耗额度；题目及进度事务提交后才记录本批完成。

当前已完成规则记录、公开入口核对，以及用户注册后提供的 API Key 的本机明文保存和回读校验；此前临时创建的 DPAPI 加密文件已删除。每日导入任务和题目入库尚未实现，后续可读取上述凭据文件进行实际接入验证。

## 13. 创维 75A4E：HDMI 观看中切入答题，解锁后恢复

### 13.1 已确认的设备条件和边界

- 设备：创维 75A4E，外接 HDMI 信号源。
- 权限：没有厂商授权；不假设具有平台签名、系统应用身份或 root。
- 尚未知：当前酷开／Android 固件、能否安装自制 APK、是否支持 ADB，以及该固件对普通 App 开放了哪些电视输入接口。
- 目标流程示例：`HDMI2 画面 → 到时进入电视内置答题 App → 答题或密码解锁 → 恢复 HDMI2 画面 → 开始下一轮`。

这要求同时满足进入答题、锁定期间防切源绕过、解锁后恢复来源三项。仅能打开全屏 App、显示悬浮窗或列出 HDMI 输入，都不等于三项已经成立。

### 13.2 可以复用什么，不能据此推断什么

优先复用 Android TV Input Framework 的公开契约和普通应用可调用的播放入口，再做当前机型的最小适配。

- `TvInputManager.getTvInputList()` 可以列出系统已注册输入，但厂商固件可能不注册其硬件 HDMI 路径。
- `getInputState(inputId)` 表示连接／待机／断开，不表示“用户当前正在看这个 HDMI”。多个端口同时连接时尤其不能据此猜测当前源。
- `TvContract.buildChannelUriForPassthroughInput(inputId)` 可以构造 HDMI 等直通输入 URI。可测试系统播放器是否接受对应 `ACTION_VIEW` 请求；构造出 URI 或找到 Activity 处理器不代表硬件已切换成功。
- 当前 AOSP 的 `getCurrentTunedInfos()` 是 `@SystemApi`，需要 `ACCESS_TUNED_INFO`；权限定义为 `signature|privileged|vendorPrivileged`，普通 APK 不能通过普通运行时授权获得。
- `HdmiTvClient` 是系统 API，CEC 控制相关 `HDMI_CEC` 权限同样属于签名／特权级。不能把声明权限或反射调用当作获得权限，也不能承诺 ADB 的普通 `pm grant` 能解决。
- HDMI 硬件视频层、系统信号源菜单和遥控器处理可能不经过本产品 Activity。仅靠 `onKeyDown`、隐藏导航栏或强制置顶，不能据此保证信号源键、实体按钮和 CEC 都无法绕过。

找到的历史酷开 WebView SDK 仓库最后更新于 2018 年，未构成 75A4E 当前固件具备切源能力的证据，不直接引入为主依赖。开源代码可供阅读，不会授予厂商系统权限。

### 13.3 首版最小实现顺序

1. **确认安装与运行**：确认能装普通自制 APK，读取实际系统版本及 ABI；用最小原生程序验证在 HDMI 播放时计时是否继续、是否能进入本产品界面。不能安装时不继续编写完整电视客户端。
2. **枚举与恢复测试**：列出真实 `inputId` 和可解析的公开播放入口；由家长选择一个实际 HDMI 口，先验证“进入答题 App→回到该 HDMI”的最小往返。
3. **确认来源记录方式**：若固件提供普通应用可用的当前源信息，就在锁定前捕获；否则只支持家长明确配置的固定恢复口，设备状态标记为“恢复指定 HDMI”，不宣称能自动记住任意当前源。
4. **验证防绕过**：在答题期间测试遥控器信号源、Home、返回、电视实体按钮及 HDMI-CEC 抢占。可获得的系统配置或明确授权的辅助功能，仅在实测有效时使用；菜单位置点击或固定按键序列不能作为跨固件可靠接口。
5. **接入业务周期**：前述能力通过后再接入题库、服务端间隔、判题及家长密码。数据接口及题目页面与其他客户端共用。

最低验收是“在这一台电视的这一固件上完成实际闭环”。如果只能显示答题提醒但能立即用切源键回到 HDMI，必须标为不满足可靠锁定，不把它作为本需求已完成的结果。

### 13.4 来源快照、授权与恢复

来源快照在切入答题前保存，至少包含 `cycleId`、`sourceKind`、真实 `inputId` 或明确配置的目标、`captureMethod`、`capturedAt`；若将来明确支持直播源，再增加对应频道信息，当前不扩展直播业务。

- 仅在本周期第一次进入答题时捕获。锁定期间的前台变化、错误答案、进程恢复或 CEC 事件不覆盖原目标。
- 先持久化“需要限制”状态和恢复目标，再执行进入答题，避免切入后丢失原来源。
- 退出画面或收到切源事件不是解锁。只有当前周期服务端判题通过，或本地家长密码正确，才能请求恢复 HDMI。
- 解锁授权先持久化，再执行恢复。恢复失败进入 `SourceRestorePending`，保留授权并提供重试／家长处理入口，不让孩子重新答题。
- 只有来源恢复确认后才建立下一轮计时。若无法读取实际输入状态，应明确是“恢复请求已发出、确认待实测”，不能仅依据 `startActivity` 无异常就记录成功。
- 外接设备关闭或 HDMI 线拔出时，区分“切回目标口但没有信号”和“切源命令失败”；不随机改选其他接口。切回原画面不代表外部机顶盒／游戏机会暂停或回到切出时的播放进度。
- 答题期间还要检查外部画面或声音是否仍在播放。普通覆盖层如果遮不住硬件视频层，或孩子仍能恢复外部内容，不能通过验收。

### 13.5 遥控器和输入题

电视答题界面必须可全程用方向键和确认键操作，始终显示当前焦点；家长密码入口无需触摸。输入题使用电视输入法，或接在电视上的 USB／蓝牙键鼠。接在 HDMI 外部设备上的键盘不会因为电视切换画面就自动控制本产品。

返回键可以关闭输入法或返回本产品内部页面，不能作为解除限制；信号源等由系统先处理的按键仍按固件能力验证。电源待机后保存周期，唤醒后检查限制状态，不能因待机自动通过答题。

### 13.6 普通应用路径不成立时

若当前固件没有可用的公开切源／防绕过入口，则在“无厂商权限”的条件下，不承诺仅靠纯 APK 完成可靠切源锁定。届时再由家长选择更改条件，例如获得厂商提供的合法控制入口，或采用可控制的外置 HDMI 切换器，在外接内容和独立答题设备之间切换；不擅自修改电视固件或购买硬件。

外置 HDMI-CEC 控制也必须实测，不能视为任意电视、任意输入源都能恢复的通用替代。当前阶段不把未验证的硬件方案加入默认实现。

### 13.7 本轮依据与验证状态

本轮已完成 Android 官方 TV 输入／遥控器文档和 AOSP 源码的只读核对。没有连接该电视、安装探测 APK、实际切换 HDMI 或验证锁定，因此型号支持状态仍为“待实机检测”。

参考来源：

1. Android TV 输入服务：<https://developer.android.google.cn/training/tv/tif/tvinput?hl=zh-cn>
2. 直通输入 URI：<https://developer.android.google.cn/reference/android/media/tv/TvContract?hl=en>
3. AOSP 输入列表、连接状态与当前播放信息：<https://github.com/aosp-mirror/platform_frameworks_base/blob/main/media/java/android/media/tv/TvInputManager.java>
4. AOSP `TvContract`：<https://github.com/aosp-mirror/platform_frameworks_base/blob/main/media/java/android/media/tv/TvContract.java>
5. AOSP CEC 电视客户端：<https://github.com/aosp-mirror/platform_frameworks_base/blob/main/core/java/android/hardware/hdmi/HdmiTvClient.java>
6. AOSP 权限定义：<https://github.com/aosp-mirror/platform_frameworks_base/blob/main/core/res/AndroidManifest.xml>
7. Android TV 硬件和遥控器要求：<https://developer.android.google.cn/training/tv/start/hardware?hl=zh-cn>
8. 历史酷开 SDK 仓库：<https://github.com/fanyanbo/CoocaaOSWebViewSDK>
