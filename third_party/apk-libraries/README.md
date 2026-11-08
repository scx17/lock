# APK 解析与验证依赖

Android 发布接口使用以下 LGPL v3 库，保留原始许可证文本：

- [avast/apkparser](https://github.com/avast/apkparser/tree/7fcaee440f68)，版本固定在 `server/go.mod`／`go.sum`，清单和资源解析。原文见 `apkparser-LICENSE.txt`。
- [avast/apkverifier](https://github.com/avast/apkverifier/tree/d0e1a791cd5a)，版本固定在 `server/go.mod`／`go.sum`，APK 签名验证。原文见 `apkverifier-LICENSE.txt`。

项目没有修改这些依赖。服务端的应用源码和构建输入位于本仓库 `server/`，构建方式见 `docs/build-environment.md`；依赖源码可按固定提交获取，或从 Go 模块缓存取得。替换库后可在 `server/` 执行 `go mod edit -replace github.com/avast/apkparser=/path/to/apkparser`、相应的 apkverifier replace，再 `go build ./cmd/quizlock-server` 重新链接。

这些依赖用于 Go 服务端，Android 安装与临时文件分享使用 Android 系统和 AndroidX 公开接口。分发服务端二进制时应同时保留这些声明、许可证以及相应源码和重新构建材料。
