# Android 本机启用与关闭设置验证

日期：2026-11-07（本机时区）。仅使用用户指定的 Redmi K60／Android 13，经已有 Wi-Fi ADB 连接；未运行模拟器，未安装额外测试 APK。

## 行为

- 家长密码停用后，重新打开“答题锁屏”，直接点击首页“启用守护”开始新周期，无需再次输入密码。已配置的恢复密码和悬浮窗权限仍为运行前提。
- 已启用时按钮显示“守护已启用”并禁用；重新打开设置和恢复服务沿用当前周期。
- 首页右上角固定显示“关闭设置”；家长设置弹窗显示“关闭”。两者只关闭界面，后台守护继续计时。停用与敏感设置仍需家长密码。
- 本机启用事件先持久化，再按本地序号补报。离线停用再启用会取消旧题目；重复补报不影响新题目。服务端保留后台命令与本机事件的控制顺序。

## 真机结果

通过应用内下载、同签名校验和 MIUI 系统确认，从0.2.3-dev（5）升级到0.2.4-dev（6），实际安装版本已独立核对。保留已有绑定、授权和家长密码。安装后恢复本应用原有悬浮窗授权。

| 检查 | 实际结果 |
| --- | --- |
| 首页启用 | 从持续停用直接进入倒计时，没有密码弹窗或密码输入框 |
| 后台状态 | actualMode 与 desiredMode 均为 enabled，phase 为 Counting；本地事件序号递增 |
| 重复操作 | 已运行按钮禁用，避免重复开始 |
| 关闭家长设置 | “关闭”按钮可见且可点击，周期 ID 和本地事件序号保持 |
| 关闭首页 | Activity 退出，守护服务继续；后台仍为 Counting，同一周期 |
| 重新打开首页 | 显示“守护已启用”，周期 ID 和事件序号不变 |
| 密码停用 | 原密码验证成功，持续停用、周期清空；测试后恢复原停用状态 |

已检查首页与家长设置弹窗截图。证据保存在忽略的 `output/android-updates/`：`local-enable-before.json`、`local-enable-enabled.json`、`local-enable-window-result.json`、`local-enable-final.json`、`enable-main-before.png`、`enable-main-after.png`、`enable-parent-settings-close.png`、`enable-reopened.png`、`enable-final-stopped.png` 及安装器截图。

## 工程验证

- Android APK 构建、七项 JVM 测试、Lint 通过，无 Lint 问题。
- Go 全量测试与 vet 通过；新增本机启用的顺序、幂等、离线启停旧题取消、远程停用回执顺序，以及恢复密码未配置／错误停用标识拒绝的回归测试。
- 开发包为 `output/android/quizlock-android-0.2.4-dev-debug.apk`，SHA-256：`63c38edcbbcd4fa423b66cf09818b05c35463d1872432d6883bdefd476cca4a4`。

本轮验证针对重新启用和界面关闭，没有把短时倒计时验证计作完整300秒实跑、真实重启或长期后台保活通过。离线事件顺序由 Go 回归覆盖，本轮未对手机断网重演该流程。
