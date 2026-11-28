# 架构决策记录

既有的 [Core + 第一方插件](../core-plugin.zh-CN.md) 与 [个人助手](../personal-agent.zh-CN.md) 决策作为兼容基线。

## ADR-001 · 由 filelock 提供 OS 独占锁

状态：已实施。

artifact、library、connector 和 workspace 已经使用 `filelock`；scheduler 自行重复了阻塞 flock，daemon 自行重复了非阻塞 flock。并且 CLI 仅为探测 daemon 存活就导入了 daemon、调度和传输组装。

备选方案是让所有调用复用按路径加锁，或把现有描述符上的非阻塞锁移到同一 OS 实现。PID 文件必须保持锁、改写和探测都发生在所打开的文件描述符上，按路径 API 会迫使调用方重开文件。采用后一方案。普通存储用 `filelock.Lock`，PID 模块通过 `TryLock` 持有同一描述符并区分竞争与普通 I/O 错误。CLI 与 daemon 都依赖 `pidfile`，服务启动和通道仍由 daemon 管理。

保留 `~/.gg/ggd.pid`、`jobs.lock`、用户权限、单实例退出、Electron sidecar 降级和不支持 flock 时拒绝守护进程启动的行为。只有实际锁竞争会被 PID 探测认作运行中。Session 的 O_EXCL 租约仍由 session 管理，其陈旧写入和恢复契约与 flock 不同。

Go 测试扫描所有平台变体，要求相关核心包与适配器按方向依赖，直接 flock 调用集中到 `filelock`。锁竞争、释放、陈旧 PID、权限迁移及 sidecar 行为由现有和补充用例验证。

## ADR-002 · 文档发布清单决定站内路由

状态：已实施。

原先链接改写把所有一级 Markdown 当成站内页面。生成器只复制清单中的文章，导致从 README、架构与使用说明指向两份新设计文档的 14 条链接使生产构建失败。

可以把缺失的页面逐个加入站点，也可以让链接解析复用生成器的发布清单。前者会扩大公开站点范围，并保留同样的漂移。采用清单方案，保持现有双语页面与站内 URL。脚本按源文件位置解析仓库相对链接，从清单获取已发布页面的路由。其余目标保留为 GitHub 源文件链接。开发监听也使用同一清单。

VitePress 仍检查站内死链。CI 执行生产文档构建，使用已有的 make check 跑 Go 门禁。build:web 已执行类型检查，因此 CI 只运行一次 tsc。

## ADR-003 · 会话目录权限由路径来源决定

状态：已实施。

JSONL 库打开任何路径前都执行父目录 chmod。CLI 给出显式文件时，父目录可能是用户自己的共享目录。可取消全部权限升级，或把旧安装的升级限定为 FileRepository 通过受管 ID、最新会话或创建流程选中的位置。选择后者，保留现有的存储目录隐私保护和旧数据恢复。

显式路径仍用相同的 JSONL 打开、创建、迁移与写租约机制。新建父目录的请求权限为 0700，新建会话文件为 0600。CLI 回归用例覆盖显式创建与恢复，Repository 用例覆盖受管创建、ID 和最新打开。
