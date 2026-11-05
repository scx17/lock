# 构建环境记录

本文件记录本轮实际观察结果，未运行的检查不标为通过。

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
