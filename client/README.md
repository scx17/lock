# Windows 客户端构建与组件

`QuizLock.Windows` 提供系统服务托管、本机受保护通信、会话助手及 SEB 接入；`QuizLock.Agent` 只负责受管用户界面。业务周期、私有答案和同步在 `server/cmd/quizlock-client` 的 Go 本地引擎实现，仅注册一个 `QuizLock` Windows 服务。

安装脚本在首次和覆盖安装时均设置并校验服务为开机自动启动，等待服务实际运行后才报告完成。系统服务在受管账户登录后启动会话助手；安装后的开机启动无需用户另设启动项。停用仅对本次运行有效，客户端进程或系统服务重新启动后自动开启守护；已启用周期和奖励保留，本机也可无需密码立即重新启用。

## 构建

在完整仓库根目录执行：

```powershell
powershell -NoProfile -File scripts/publish-client.ps1 -Version 0.7.3-dev
```

构建机需要 Go 1.27.3、Python 3.9+、VS 2019 MSBuild 和 .NET Framework 4.8 引用程序集，以及已恢复 NuGet 依赖的 SEB `v3.10.3` 源码和固定VC++ x64离线运行库。路径、版本及摘要见 `docs/build-environment.md`，可用 `-SebSource`、`-GoPath`、`-MSBuildPath`、`-VCRedistPath` 指定文件。目标电脑无需 Go、Python 或 Node.js，包内运行库不临时联网下载。

脚本固定 SEB commit `ebe28a2553894a5f67d8c69175679f4ca832f73b`，只在 `output/client-build/<唯一目录>/source` 应用 `scripts/patch-seb.py`；不修改依赖原目录。构建必须通过 SYSTEM 身份及真实 SEB 配置映射测试才打包。

ZIP条目统一使用标准斜杠，打包后调用本版本引擎的 `verify-package` 校验版本、必要文件和路径，失败即中止发布。

## 随包源码与许可证

SEB 来源为 <https://github.com/SafeExamBrowser/seb-win-refactoring>，沿用随包 `SEB-LICENSE.txt` 的 MPL 2.0。`Source/SEB-v3.10.3-source.zip` 保存上述原始提交，`Source/scripts/patch-seb.py` 和 `Source/client` 保存本版本接入补丁与本机桥接源码。

复核修改时，将该源码包解压到完整仓库的 `output/client-build/review/source`，在其中创建 `.quizlock-build-source` 标记，再执行：

```powershell
python scripts/patch-seb.py --source output/client-build/review/source --project .
```

完整构建仍使用发布脚本，NuGet 包在构建机恢复。`Licenses` 保留 Go、NuGet、CEF、CefSharp 及 KaTeX 的可用许可证、声明和包元数据，不包含任何账号、设备凭据或题源 Key。

真实桌面隔离、中文输入、多屏和安装卸载须在专用 Windows 环境验证。编译、模拟时钟及浏览器答题通过不代表这些系统行为已验收。

产品授权使用固定发行公钥，服务端签发配置、本机间隔／范围与管理密码说明见 docs/licensing-setup.md。私钥仅配置到签发服务器，不进入客户端构建副本或安装包。

## 版本更新

新包携带 `version.json`，后台可上传发布，托盘通过管理密码确认更新。服务从私有数据目录启动独立Go更新器，完整替换程序并核对健康回执，失败回滚；使用与边界见 [版本更新说明](../docs/client-updates.md)。

0.7.1-dev 增加桌面控制面板和本机无需密码启动守护，停用及敏感设置仍需管理密码。快捷方式使用 `--settings`；助手已运行时唤起原控制面板，关闭窗口不退出助手。服务、Runtime 和 Agent 使用同一份桥接程序集，升级时必须一并替换。

0.7.2-dev 修复奖励永久延长所有后续周期的问题。当前出题奖励、下一轮待用奖励和下次休息奖励分别保存，各自在对应周期使用一次，保留答对奖励及30分钟上限。

0.7.3-dev 在客户端进程或系统服务启动时默认开启守护，不沿用上次停用；本次运行内仍可验证密码停用。已启用的周期、答题恢复授权及奖励保留。安装脚本对新装和覆盖安装均校验开机自动启动。
