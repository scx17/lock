# APK 验证夹具

`update-42.apk`、`update-43.apk`、`update-44.apk` 是没有代码和权限的最小测试 APK，分别使用 versionCode 42、43、44；最后一个使用其他包名，供拒绝路径验证。版本名分别为 `0.2.1-dev`、`0.2.2-dev`、`0.2.3-dev`。

使用 Android SDK aapt2 与 apksigner 生成，minSdk 30、targetSdk 37，启用 v2／v3 签名。测试专用 RSA 密钥在临时目录生成后删除，未与产品签名或发行密钥混用；这里只保留含公钥证书的 APK。不要安装这些没有代码的测试夹具。

Go 测试直接验证真实签名、篡改拒绝、错误包名、版本去重、发布／下载和撤回，无需运行时依赖 Android SDK 或 Java。
