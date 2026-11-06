# Windows x64 客户端 0.7.0-dev

本目录提供已构建的完整 Windows 客户端，包含 SEB、托盘助手、Go 本地引擎、离线题库、VC++ 离线运行库、安装脚本及许可证。目标机器无需 Go、Python、Node.js 或源码编译环境；需要 Windows x64 和 .NET Framework 4.8。

安装包按 40 MiB 分成 6 卷，随 `git pull` 下载，不需要 Git LFS。合并后是标准 ZIP，可用于首次安装，也可上传后台“客户端版本”。

## 合并安装包

在仓库根目录执行。

Windows PowerShell：

```powershell
powershell -NoProfile -File releases/windows/0.7.0-dev/assemble.ps1
```

脚本先校验全部分卷，再生成同目录的 `quizlock-windows-x64-0.7.0-dev.zip` 并校验完整 SHA-256。已有相同安装包时直接复用；不会覆盖摘要不同的文件。可用 `-OutputDirectory C:\QuizLock-download` 指定其他输出目录。

Ubuntu：

```bash
cd releases/windows/0.7.0-dev
sha256sum --ignore-missing -c SHA256SUMS && \
cat quizlock-windows-x64-0.7.0-dev.zip.00{1..6} > quizlock-windows-x64-0.7.0-dev.zip && \
sha256sum -c SHA256SUMS
```

Ubuntu 只负责合并和校验，完整客户端在 Windows 上运行。ZIP 解压后，按 [离线客户端使用说明](../../../docs/offline-client.md) 在专用 Windows 环境安装。

## 构建与校验记录

| 项目 | 本次结果 |
| --- | --- |
| 构建日期 | 2026-11-05 |
| 产品源码提交 | `c83f0af1c8d685383c32cb805d9e5d385bf8d13c` |
| SEB 源码提交 | `ebe28a2553894a5f67d8c69175679f4ca832f73b` |
| 构建命令 | `powershell -NoProfile -File scripts/publish-client.ps1 -Version 0.7.0-dev` |
| ZIP 大小 | 228962447 字节 |
| ZIP 条目 | 505 |
| ZIP SHA-256 | `2de61c53b1505bbed7830416a8b24284d8434f1bd29f5cbeef4538c45161b80a` |
| 原生构建与测试 | Windows 桥接、助手、SEB Service／Browser／Client／Runtime 编译通过；SYSTEM 身份与真实 SEB 配置映射测试通过 |
| 完整包验证 | 包内版本、必要文件、路径和 ZIP CRC 通过；未包含签发私钥或题源 Key 内容 |
| 发布与下载验证 | 完整包后台上传、密码确认下载、摘要一致、ready 状态、撤回和断网保留原版本通过；页面无 JavaScript 错误和移动端溢出 |
| 分卷交付验证 | Windows PowerShell 与 WSL Ubuntu 均成功合并，完整摘要与原包一致；缺失或损坏分卷被拒绝，已有不同内容的文件保留 |

这是开发版本。真实 Windows 服务安装、桌面隔离、服务更新及断电恢复仍待专用测试环境验收；本次未在日常桌面安装服务或执行锁屏。
