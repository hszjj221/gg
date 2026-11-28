# 架构决策

## G01 组成根与本地实例状态

状态为已实施。

现状：`gg job add` 仅探测 `ggd.pid` 的锁，却导入组装完整运行时和传输层的 `internal/daemon`。Daemon 启动和 status 也使用这份状态。

考虑三个方案：

1. 沿用当前包边界，调用处简单，CLI 持续依赖 daemon 组装细节。
2. 通过 CLI 注入探测函数，CLI 逻辑容易替换探测，但其进程入口仍需装配 daemon。
3. 由 `internal/daemon/instance` 持有完整锁协议，将获取、探测与竞争错误作为一套小契约供两个入口使用。

选择第三项。删除 CLI 与 daemon 的组成依赖，所有调用共享同一进程锁模块。删除该模块会使锁文件路径、存活判断和失败语义散落在多个入口。保留锁路径、权限、非阻塞争用、旧 PID 文件和 sidecar 降级。Go 导入约束覆盖不同平台选择的生产源码。


## G02 平台文件锁所有权

状态为已实施。把 flock 调用、争用识别和非 Unix 错误归入 `filelock`。考虑仅合并 scheduler 与通用阻塞锁，但这样 daemon 仍要自行维护平台实现。考虑用同一种阻塞策略，也会破坏 daemon 立即返回和 sidecar 降级。选择保留按路径阻塞加锁与按已打开文件描述符非阻塞加锁两个入口，共用一个平台实现。移除 scheduler 和 daemon 的平台文件。删除该共享模块会让两组调用方重新承担平台处理和争用语义。

调度任务和运行记录仍使用 `jobs.lock`。daemon 继续锁定 `ggd.pid` 的 inode，关闭文件描述符释放锁，探测与旧进程相互兼容。session 的 O_EXCL 文件租约有独立的跨平台恢复与转移契约。scheduler 的底层锁错误由共享实现提供细节，保留 scheduler 上下文。Go 测试解析生产源码，要求系统 flock 由 `filelock` 持有。


## G03 私有快照原子发布

状态为已实施。完整快照的同目录临时文件、0600 权限、写、关闭、rename 与失败清理归 `atomicfile.WritePrivate`。考虑在每个 domain 维护写入器，也考虑提供可配置的流式、Sync、权限和取消选项。选择只暴露等价的私有字节快照操作，迁移 artifact、connector、library、workspace、Telegram chat、KB 及 scheduler。删除它会把文件替换和失败清理分散给这七个存储包。

各存储保留编码、事务与锁所有权。KB 和 scheduler 用每次唯一临时文件取代固定路径，旧临时文件与稳定路径可并存。明确要求流式限制、Sync 或外部文件元数据和取消的路径继续保持自己的契约。部分底层文件错误现在带统一的写入步骤描述。
