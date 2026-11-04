# M0 构建与恢复验证记录

## 已实际执行

1. 从官方元数据选择 Go 1.27.3，下载 Windows x64 归档并核对 SHA-256；独立解压，不覆盖现有 Go 1.20.1。
2. 构建 `windows/amd64` 和 `linux/amd64` 后端，关闭 CGO，资源直接嵌入。
3. Windows 程序后台启动；Linux 程序在 WSL Ubuntu 启动，`/healthz` 返回 `ok`，`/setup` 包含防伪字段；Linux 动态链接检查返回 `not a dynamic executable`。
4. 检出 SEB v3.10.3，记录 commit 与 tree，下载本地 .NET Framework 4.8 引用程序集。
5. 使用 VS 2019 MSBuild 编译上游服务 Release／x64 成功。
6. NuGet 还原 packages.config，随后 MSBuild `/restore` 补齐 PackageReference，Runtime 与 Client Release／x64 构建成功。

## 尚未执行

- 自有完整性模块与签名验证。上游 Runtime 已构建，但提示未包含可选完整性模块。
- 受限桌面、中文输入、多屏、崩溃恢复及管理员恢复操作。
- Windows 服务安装与真实运行。

用户确认暂时没有可恢复的 Windows 测试环境，继续代码实现。这些项目仍为待验证，不将服务编译成功写成锁屏能力通过。
