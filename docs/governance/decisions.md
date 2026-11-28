# 架构决策记录

既有的 [Core + 第一方插件](../core-plugin.zh-CN.md) 与 [个人助手](../personal-agent.zh-CN.md) 决策作为兼容基线。

## ADR-001 · 由 filelock 提供 OS 独占锁

状态：已实施。

artifact、library、connector 和 workspace 已经使用 `filelock`；scheduler 自行重复了阻塞 flock，daemon 自行重复了非阻塞 flock。并且 CLI 仅为探测 daemon 存活就导入了 daemon、调度和传输组装。

备选方案是让所有调用复用按路径加锁，或把现有描述符上的非阻塞锁移到同一 OS 实现。PID 文件必须保持锁、改写和探测都发生在所打开的文件描述符上，按路径 API 会迫使调用方重开文件。采用后一方案。普通存储用 `filelock.Lock`，PID 模块通过 `TryLock` 持有同一描述符并区分竞争与普通 I/O 错误。CLI 与 daemon 都依赖 `pidfile`，服务启动和通道仍由 daemon 管理。

保留 `~/.gg/ggd.pid`、`jobs.lock`、用户权限、单实例退出、Electron sidecar 降级和不支持 flock 时拒绝守护进程启动的行为。只有实际锁竞争会被 PID 探测认作运行中。Session 的 O_EXCL 租约仍由 session 管理，其陈旧写入和恢复契约与 flock 不同。

Go 测试扫描所有平台变体，要求相关核心包与适配器按方向依赖，直接 flock 调用集中到 `filelock`。锁竞争、释放、陈旧 PID、权限迁移及 sidecar 行为由现有和补充用例验证。
