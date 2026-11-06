# 客户端版本更新验证

日期：2026-11-05。开发版本：0.7.0-dev。

## 已验证

- Go全量 `go test ./...` 通过；后续修改对 `clientupdate`、`offline`、`web` 和客户端命令分别复测通过。`go vet ./...` 及后续受影响包静态检查通过。
- 覆盖语义版本排序、独立签名域、发行公钥、被篡改的清单及下载、ZIP穿越／反斜杠／链接／重复路径／保留名／解压体积、版本不一致和撤回。
- 安装事务使用模拟服务，验证完整替换、私有数据保留、启动健康检查失败后恢复原目录、拒绝不完整或篡改包时不停止服务。
- 本地引擎验证密码错误与旧版本确认被拒绝，锁屏和恢复桌面阶段禁止安装，安装期间暂停但不清零计时，消费安装回执、失败重试及中断超时后继续运行；未授权设备可更新。
- 更新上传缺少CSRF请求头时，不读取大文件正文；浏览器验证管理员登录与CSRF、设备凭据边界。
- `python -X utf8 scripts/smoke-client-updates.py` 的3MiB夹具及 `--package output/client/quizlock-windows-x64-0.7.0-dev.zip` 的完整包闭环通过：发布、错误ZIP拒绝、密码确认下载、SHA-256一致、设备实际版本及ready状态、撤回、断网保留原版本。两个页面1440／390像素无页面级溢出，pageerror为空，已检查截图。
- 修改后的Windows桥接、助手、Service／Browser／Client／Runtime编译通过，SYSTEM身份验证和真实SEB配置映射门禁通过。
- Windows／Linux服务端构建通过，Linux发布程序的版本、healthz和内嵌首次设置页已启动验证。
- OpenAPI的68处引用有效，Python与PowerShell语法、PowerShell BOM／CRLF及Git空白检查通过。

## 打包修正

Windows原打包命令写入反斜杠ZIP条目，完整包被安全校验拦截。发布脚本现使用明确的标准斜杠条目名，打包后调用本版本引擎的 `verify-package` 门禁；未增加旧包兼容逻辑。

最终安装包：`output/client/quizlock-windows-x64-0.7.0-dev.zip`，228962443字节，505个条目。

SHA-256：`b2b822587183a4113060254f0dd1328bd6726d4283c9cad1067ed0366bc60a09`。

ZIP CRC、原始路径、必要文件、版本元数据及独立引擎版本验证通过；逐项确认未包含签发私钥或题源Key内容。产物与日志在忽略的 `output/client-updates/` 和 `output/client/`。

## 尚未验证

未在日常桌面安装服务、执行真实锁屏或替换Program Files。SYSTEM下真实服务更新、桌面恢复后安装、物理断电恢复及Home／Pro环境仍需专用Windows测试机验收。模拟回滚和原生编译通过不代表这些系统行为已验收。

0.6.0-dev没有更新入口，需要管理员先手动安装一次支持更新的版本；后续使用托盘“版本更新”。操作说明见 [客户端版本更新](../client-updates.md)。
