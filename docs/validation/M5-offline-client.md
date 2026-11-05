# M5 离线客户端工程验证

记录日期：2026-11-04，本机时区。版本 `0.5.0-dev`。本记录覆盖实现、编译、模拟及浏览器闭环；真实 Windows 锁屏验收尚未完成。

## 实现结果

- 首次内置8道自编通用基础算术题，答案逐题复核，包含单选、多选、判断、输入四类。来源和复核表见 `server/internal/starter/review.md`，不把题源草稿自动发布。
- 本地Go引擎保存私有题库、标准答案、周期、密码哈希、停用、错题权重及待补报。默认300秒、全库；断网独立判题，答错换题，答对持久化恢复授权，恢复回执后开始下一完整周期。
- 单一SEB服务托管引擎，复用原Communication的WCF NetNamedPipe，并使用私有stdin/stdout控制子进程。SYSTEM生成只读启动配置，网页仅取题面和提交答案，没有管理或恢复接口。
- 自动同步已发布题库的新增、修改和撤回，分页全部校验后原子切换。离线作答由服务器按原题目版本重新判分、顺序补报、幂等更新错题；后台每五秒刷新客户端状态，十五秒无心跳显示离线。

## 已执行检查

| 检查 | 实际观察结果 |
| --- | --- |
| Windows Go全量 `go test ./... -timeout 120s` | 全部通过；后补的catalog、device、integration和offlinehttp测试分别复测通过 |
| `go vet ./...` | 通过；新增测试后的相关包再次检查通过，gofmt无待格式化文件 |
| 默认周期与本地判题 | 无服务器8题、299秒不到期／300秒到期、四类判题、答错换题、请求幂等、恢复后新周期通过 |
| 持久状态与时间 | 密码持续停用、重启保留、睡眠不累计、修改日历时钟不重置、启动身份及检查点恢复通过 |
| 题库增量 | 205条跨三页、分页期间编辑／撤回不混入快照、后续增量不丢失；游标失配重置、内容及链摘要、不完整暂存、迟到响应拒绝及空服务器不回填通过 |
| 补报与统计 | 乱序拒绝、未知版本拒绝、同标识不同内容冲突、整批失败回滚、旧答案版本判题、重复不计数及设备隔离通过 |
| 本地HTTP权限 | 不返回答案或私有状态，拒绝伪造passed、错误Host及HTTP管理／恢复路径；不能以网页调用改变授权或启停 |
| Linux原生测试 | WSL Ubuntu运行offline 5项、catalog 2项、device 5项，全部通过 |
| Windows原生桥接 | 修改后的Service、Browser、Client、Runtime、Windows DLL及Agent编译通过；SYSTEM SID身份接受、普通组SID拒绝、外部URL拒绝通过 |
| 真实SEB配置映射 | 使用SEB XmlParser及DataMapper解析生成配置，确认本机startURL、新桌面、Mandatory服务、Exam模式和实际enableSessionVerification字段 |
| Edge离线闭环 | 阻断非127.0.0.1请求，四类页面提交错误／正确答案、本地授权及恢复回执通过；没有页面异常 |
| Edge重连与后台 | 自动登记、题库更新、8次离线作答／4次错误补报通过；后台在线／8题／待报清零、退出后离线通过 |
| 既有浏览器回归 | smoke-web及smoke-devices通过，含课程、采集、两设备、公式、提醒与错题统计；1440／390像素无横向溢出，相关截图已实际检查 |
| 契约及脚本 | OpenAPI YAML及53处引用解析通过；4个PowerShell脚本AST与UTF-8 BOM／CRLF通过，相关Python AST通过 |
| 打包检查 | ZIP路径、必需文件和CRC通过；含CEF／CefSharp／Go／KaTeX声明及SEB原始源码与接入源码，不含私有数据库、日志或题源Key内容 |
| 包内引擎 | 从最终ZIP取出exe，用临时目录configure及--check，实际返回0.5.0-dev、300秒、8题、密码就绪及离线；未启动系统锁屏 |
| VC++离线依赖 | dumpbin确认CEF所需运行库；随包14.51.36247.0微软签名Valid，SHA-256匹配，未在当前机器执行安装 |

构建：`powershell -NoProfile -File scripts/publish-client.ps1 -Version 0.5.0-dev`。

浏览器：`python scripts/smoke-offline.py`、`python scripts/smoke-devices.py`、`python scripts/smoke-web.py`。它们均使用临时库及 `--import-enabled=false`，没有启动真实 `runtime/server` 或再次消耗题源额度。

## 交付产物与证据

- 安装包：`output/client/quizlock-windows-x64-0.5.0-dev.zip`，`228720446`字节、520个ZIP条目。
- SHA-256：`b25b540b059b4b5860afb52635f18a672f90f5e4eb643c9ac8746c6e530bd3c7`。
- 构建日志：`output/client-publish-final.log`；打包检查：`output/client-package-validation.json`。
- 页面截图：`output/smoke-offline/offline-single_choice.png`、`output/smoke-offline/offline-multiple_choice.png`、`output/smoke-offline/offline-true_false.png`、`output/smoke-offline/offline-short_text.png`、`output/smoke-offline/client-online.png`、`output/smoke-offline/client-offline-mobile.png`。
- 使用、配对、数据目录与卸载说明：`docs/offline-client.md`。原上游依赖工作区保持未修改。

## 待专用环境验收

当前未提升为管理员，用户暂时没有专用Windows测试环境；没有在日常桌面安装服务、运行VC++安装程序、执行真实锁屏或修改系统限制。

仍需验证干净系统安装／卸载与运行库重启、SYSTEM下完整WCF调用、真实SEB桌面隔离与恢复、中文输入法、多屏、服务／助手崩溃、整机重启及Home／Pro两设备。Runtime仍提示未包含可选Integrity模块，不能把编译或模拟结果视为防绕过验收。

登记响应丢失后的凭据恢复、旧备份造成的作答序号缺口仍返回冲突并保留待报；备份恢复、真实HTTPS部署及48小时／连续两次06:00观察保留M6／M7验收，不声明已完成。
