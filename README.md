# 答题锁屏

Go + SQLite 后端与 Windows 答题锁屏客户端。后端使用内嵌页面，部署不需要 Go、Python、Node.js 或独立数据库服务。

## 当前状态

已实现后端基础：首次本机创建家长账号、登录退出、CSRF 校验、持久化私有数据库与密钥、健康检查和内嵌页面。Windows 和 Linux x64 运行包均已实际启动验证。

题库导入、每天北京时间 06:00 用完题源免费 200 条额度、多设备管理和 Windows 锁屏正在按计划实施。具体进度见 [实施状态](docs/implementation-status.md)，当前运行包尚未提供完整锁屏能力。

## 从源码运行

构建使用 Go 1.27.3 或更新的受支持版本。

```powershell
cd server
go test ./...
go run ./cmd/quizlock-server --data-dir ../runtime/server --import-enabled=false
```

浏览器打开 <http://127.0.0.1:8765>，首次在本机创建账号。没有默认密码。配置文件中的相对路径按配置文件所在目录解析，命令行路径按启动时目录解析，最终转换为绝对路径。

## 发布后端

```powershell
powershell -NoProfile -File scripts/publish-server.ps1 -Version 0.1.0-dev
```

产物位于 `output/server/windows-amd64/quizlock-server.exe` 与 `output/server/linux-amd64/quizlock-server`，这些构建文件不提交到源码仓库。页面和静态资源内嵌于程序，程序可在其他工作目录启动。

跨机监听必须配置 `--tls-cert` 和 `--tls-key`；本机调试默认监听回环地址。首次账号设置只允许从本机回环地址访问。私有数据目录、题源 Key、运行日志和账号信息不进入源码或静态资源。

## 方案与数据

- [详细实施计划](docs/superpowers/plans/2026-11-03-windows-v1-implementation-plan.md)
- [技术方案与题库基线](docs/superpowers/plans/2026-11-03-windows-v1-design-and-roadmap.md)
- 首批数据在 `data/question-bank/2026-11-04-batch01`：200 个真实来源 ID，已确认一组不同 ID 的同题，按已核对规则为 199 组题面；全部保持草稿，不能直接当作已审核课程题库。
- 题源 Key 沿用本机私有文件，默认 Windows 路径为 `%LOCALAPPDATA%/QuizLock/secrets/tizhuang-api-key.txt`，内容按用户要求明文保存。代码只保存路径，不保存 Key 内容。

## Windows 验证

固定 SEB `v3.10.3`，已用本地 .NET Framework 4.8 引用程序集构建上游服务。客户端与运行时、中文输入、桌面隔离及恢复还需后续构建与实际测试环境验收。用户已确认暂时没有 Windows 测试虚拟机，当前继续代码实现，不在日常桌面执行锁定测试。
