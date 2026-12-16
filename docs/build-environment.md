# 构建环境记录

本文件记录本轮实际观察结果，未运行的检查不标为通过。

## 2026-11-09 启动默认开启守护

- Go 1.27.3构建Windows0.7.3-dev引擎，全量测试及vet通过；Windows与Linux实际引擎的隔离进程验证均通过停用、退出、再次运行自动开启。
- Windows仍使用192.168.5.181的VS2019 Build Tools及固定.NET4.8引用程序集1.0.3。重建桥接、助手、测试及SEB Client；其余SEB依赖沿用摘要核验过的0.7.2-dev包，SEB Client从固定v3.10.3源码应用当前补丁后编译。完整包已部署并核对实际版本、健康PID和周期保留。
- Android0.3.2-dev（9）的AAR、APK、测试APK、JVM及Lint通过；K60未更新，仍运行0.3.0-dev（7），此前MIUI机主验证仍待完成。iOS未构建、未部署。
- 构建摘要、验证范围和备份见 [启动默认开启验证](validation/M13-windows-autostart.md)。

## 2026-11-08 Android 共用引擎构建

- Android 0.3.x 通过固定 Go Mobile `v0.0.0-20261011034528-197770444867` 生成 AAR，复用 Windows Go 引擎；工具记录在 `server/go.mod`，由 `scripts/build-mobile-core.py` 构建。
- 使用 Go 1.27.3、既有JDK17与SDK37，NDK固定28.2.13676358，当前目标 android/arm64、API30。AAR与工具放在忽略目录，不提交机器生成文件。
- 原生界面、主APK、独立测试APK、JVM测试及Lint构建通过，共用Go全量与vet通过。第三方许可47份附带在最终APK的assets中。
- K60已通过0.2.4到0.3.0的应用内覆盖升级和数据导入；0.3.1补丁已构建下载，但MIUI要求机主风险验证后才能安装，不记为已部署。
- 独立测试APK被手机拒绝安装一次，未重试。当前真机结论来自正式应用界面与专用测试周期，完整自然间隔和任意媒体播放器仍按验收记录区分。详情见 [Android对齐验证](validation/M12-android-windows-parity.md)。

## 2026-11-07 Windows 本机启用构建

- 用户指定的 `192.168.5.181` 为 Windows 10 专业版 10.0.19045，具有 VS 2019 Build Tools，使用其 `MSBuild\Current\Bin\MSBuild.exe` 构建原生桥接、助手与配置映射测试。
- 目标机缺少 .NET Framework 4.8 开发引用程序集。本次在独立临时构建目录使用上述固定 NuGet 1.0.3 包，已核对 SHA-256；没有替换系统运行库。
- Go 引擎使用本机 Go 1.27.3 交叉编译为 windows/amd64。SEB 未变更，以已发布0.7.0-dev完整包为基线，校验全部分卷及完整摘要，并确认包内 SEB 接入补丁与当前源码相同；重新构建本项目桥接与助手，将三处桥接 DLL 一并更新。SEB 原始源码、接入源码与许可证继续随完整包提供。
- 生成0.7.1-dev完整 ZIP，Linux 和 Windows 均执行本版本引擎的 `verify-package`。完整包安装保留私有数据，版本健康回执与实际服务 PID 一致。目标机使用300%缩放，窗口尺寸按可用工作区限制。

## 2026-11-07 Android 构建环境

- Linux x86_64；JDK 为本机 Temurin 17.0.19。
- Android SDK 位于 `/home/stone/Android/Sdk`，使用 Platform 37.0、Build Tools 36.0.0、Platform Tools 37.0.0。
- Android Gradle Plugin 9.3.2 与 Gradle Wrapper 9.7.1；AGP 内置 Kotlin，无额外 Kotlin Gradle 插件。
- 内置更新界面使用 AndroidX Activity 1.13.0 与 Core 1.18.0 的公开结果和 FileProvider 接口；服务端 APK 解析／签名验证依赖固定在 `server/go.mod`，许可证见 `third_party/apk-libraries/`。
- Android 工程同时构建主开发 APK 和独立 instrumentation 测试 APK。默认开发签名，不读取产品授权签发私钥；正式发行签名尚未配置。
- 本轮 Go 工具链为 `/home/stone/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.3.linux-amd64/bin/go`。
- 用户要求不运行模拟器；已通过 Wi-Fi ADB 在 Redmi K60（Xiaomi 23013RK75C／mondrian、Android 13／API 33）完成首版真实联调。构建及五项单元测试与 Lint 通过，实际验证和后续范围见 [Android 首版验证](validation/M6-android-client.md)。

## 既有 Windows 环境记录

| 项目 | 观察结果 |
| --- | --- |
| 工作系统 | Windows 11 家庭版中文版，10.0.26200，x64 |
| 当前进程 | 未提升为管理员 |
| 原 PATH Go | go1.20.1 windows/amd64，保留原安装 |
| 本项目工具链 | go1.27.3，独立解压到 `%LOCALAPPDATA%/QuizLock/tools/go1.27.3/go` |
| Go 归档 SHA-256 | `f26081f438319757f8a1b46d7d0b2c5ec7583d4038e485e0aa725cfde7885fff`，已与官方发布元数据一致性校验 |
| VS | Visual Studio Professional 2019，16.11.7 |
| MSBuild | `C:/Program Files (x86)/Microsoft Visual Studio/2019/Professional/MSBuild/Current/Bin/MSBuild.exe` |
| .NET Framework 4.8 引用程序集 | 原系统缺失；已从 NuGet 官方的 Microsoft.NETFramework.ReferenceAssemblies.net48 1.0.3 提取到本地工具目录，无需改系统安装 |
| 引用程序集包 SHA-256 | `8a7e348538e7eb91351696911689f49e3d4f63f8bab517432bbe159b8b1104a2` |
| NuGet CLI | 独立下载 6.11.1，SHA-256 `c0ddc9cb0633c4607da7e8028eb4f91248c8b74e45a68b0c79fcfa7d78c2a481` |
| Linux | WSL Ubuntu，内核 6.6.87.2-microsoft-standard-WSL2 |
| Windows 测试环境 | 未发现 Hyper-V、VirtualBox 或 VMware 命令；用户确认暂时没有测试环境，先继续代码实现 |

Go 模块与校验记录保存在 `server/go.mod`、`server/go.sum`。构建命令见 `scripts/publish-server.ps1`，使用 `CGO_ENABLED=0`。Windows 和 Linux 程序均已启动，健康检查和内嵌设置页通过；Linux `ldd` 返回 `not a dynamic executable`。

## SEB 基线

- 上游：<https://github.com/SafeExamBrowser/seb-win-refactoring>
- 标签：`v3.10.3`
- 实际 checkout commit：`ebe28a2553894a5f67d8c69175679f4ca832f73b`
- Git tree：`454cf5641f97f0946894c94064abf530a6b1715f`
- 当前检出位置：`%LOCALAPPDATA%/QuizLock/dependencies/seb-v3.10.3`，作为未修改的上游构建依赖；暂未复制进产品源码。

M0 实际检出后确认，原计划中从 API 响应读取的 `ebe28...` 应记录为 commit；以 `git rev-parse HEAD 'HEAD^{tree}'` 的结果修正，不能混淆两者。

构建使用 Release／x64、MSBuild 16.11，以及 `TargetFrameworkRootPath` 指向本地引用程序集包的 `build` 目录。上游 Service、Runtime、Client 均已编译成功。混合依赖需要先用 NuGet 还原 packages.config，再用 MSBuild `/restore` 还原 PackageReference；仅还原前者会缺少 NAudio 和 Windows SDK Contracts。

Runtime 构建提示 `Integrity module not included`，当前没有安装服务、运行锁屏或验证该模块。完整解决方案的安装工程还需要 WiX 3.11 或更新版，不能把当前可执行文件构建写成安装包验收完成。

## 离线客户端运行依赖

0.6.0-dev构建额外内嵌 `server/internal/license/public-key.txt` 的固定发行公钥；授权签发私钥不属于构建输入或运行包。初始化与部署说明见 `docs/licensing-setup.md`。浏览器测试自动准备临时密钥和测试程序，避免使用正式私钥；Windows原生桥接继续使用原有.NET Framework 4.8工具链。

`scripts/publish-client.ps1` 从固定SEB提交创建独立副本，构建修改后的Service、Browser、Client、Runtime、原生桥接与助手；当前采用ZIP和管理员PowerShell安装，不依赖WiX。源码接入及包内容见 `client/README.md`。

CEF的 `CefSharp.Core.Runtime.dll` 实际依赖 `MSVCP140.dll`、`VCRUNTIME140.dll` 和 `VCRUNTIME140_1.dll`，因此安装包附带完整微软VC++ x64离线安装程序，目标机器无需临时下载。

- 下载来源：<https://aka.ms/vc14/vc_redist.x64.exe>，仅在构建机准备，不在客户端安装时下载。
- 本轮固定版本：`14.51.36247.0`，文件大小 `18731856` 字节。
- SHA-256：`843068991DAAA1F73AD9F6239BCE4D0F6A07A51F18C37EA2A867E9BECA71295C`。
- 默认位置：`%LOCALAPPDATA%\QuizLock\tools\vc-redist-x64\vc_redist.x64.exe`；也可传 `-VCRedistPath`。
- 已观察 `Get-AuthenticodeSignature` 为 `Valid`，发布者为Microsoft Corporation；构建时校验签名和固定摘要，客户端离线只需核对固定摘要。
- 本机未执行该安装程序。真实干净系统安装及重启要求仍待专用Windows环境验证。
