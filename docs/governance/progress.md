# 架构治理进度

- 起点为 `origin/main@a8c6300`，包含第一方插件、个人模式、主动摘要和 Web/Electron profile selector。本地 `main` 是较早的审查基线 `8776b83`。
- 使用隔离分支 `hszjj221/architecture-governance`。每批提交包含迁移、兼容证据和相应约束。
- 通过 `go list` 检查生产包依赖，并按领域、存储、适配器、UI 和工具链记录[地图](map.md)。基线 `make check` 通过。
- 第一批迁移 scheduler、PID 探测和 daemon 单实例锁到共享 flock 实现，删除替代的四个 OS 文件，消除 CLI 到 daemon 的生产依赖。抽离 PID 所有权和合并重复测试，加入依赖及锁入口检查。[ADR-001](decisions.md#adr-001--由-filelock-提供-os-独占锁)
- 第一批通过全量 make check、Windows amd64 交叉编译和改动包的 race 测试。go list -deps ./cmd/gg 确认 daemon、transport 和 Telegram 已移出终端二进制依赖。基线 Web/Electron 测试 22 项通过，Web 和 sidecar 构建通过。
- 文档站基线测试 7 项通过，生产构建因不可发布的文档被改写为站内 URL 报告 14 条死链。先修复构建门禁，再处理存储文件的原子替换。涉及公开行为选择的工作见[任务池](backlog.md)。

- 第二批修复 14 条站内死链，发布清单同时驱动同步、链接和监听。10 项脚本测试及生产构建通过，重复验证了两个真实文件监听用例，检查了生成的双语页面链接。CI 增加文档构建并复用已有 Go 检查入口。[ADR-002](decisions.md#adr-002--文档发布清单决定站内路由)

- 第三批明确会话父目录所有权。修复前新用例证实显式创建和恢复都将 0755 改成了 0700；修复后均保留 0755，会话文件仍为 0600。受管目录的权限迁移、全量 make check、Windows 交叉编译和会话相关 race 检查通过。[ADR-003](decisions.md#adr-003--会话目录权限由路径来源决定)

- 第四批集中所有现存同目录文件替换，移除重复的临时文件路径；JSON、JSONL 与用户文件格式不变。失败保留旧数据，取消和 rename 失败清理临时文件，并发写入只发布完整结果。全量 make check、内部包 race 和 Windows 交叉编译通过。[ADR-004](decisions.md#adr-004--同目录文件替换统一走-atomicfile)

- 第五批统一媒体缓存与知识库连接的配置来源。端点优先级、旧索引与不匹配保护、有效配置相同的缓存复用通过回归验证。全量 make check、改动包的 race 测试及 Windows 交叉编译通过。[ADR-005](decisions.md#adr-005--客户端复用已解析的连接配置)

- 第六批集中实时订阅所有权。回归用例先复现旧审批回执清空下一条审批，迁移后通过。新增 SSE 重放过期、审批恢复和最终快照回归。前端测试 24 项以及 Web、sidecar 构建通过。[ADR-006](decisions.md#adr-006--实时订阅拥有运行中状态)

- 第七批确立应用与传输的校验边界，消除重复的 profile 与 HTTP 启动校验。应用错误、JSON-RPC 回执、无效启动未取得实例锁均有回归覆盖。make check 与 Windows 交叉编译通过。[ADR-007](decisions.md#adr-007--应用校验-profile传输映射错误)

- 第八批统一任务 timeout 与提示，验证了手动摘要从成功误报变为受 timeout 执行并记录；模型提示原文与时区有回归基线。同时删除 scheduler 审批别名与重复测试，收敛双语说明。改动包 race、文档脚本和生产构建通过。[ADR-008](decisions.md#adr-008--调度定义拥有触发规则agent-拥有无人值守审批)

- 第九批将竞争中的冷会话读取与写入修复分开。回归基线约 10 秒后失败；真实 CLI 子进程持有租约时，HTTP session.open 约 0.8 ms 返回，且 run.active 和后续 session.get 符合预期。全量 make check、内部 race、Windows 交叉编译通过。[ADR-009](decisions.md#adr-009--租约竞争时可观察会话记录)

- 第十批收敛摘要数据源选择与 demo/真实摘要的审批验证。CLI、daemon 和 proactive 的 race 测试通过。保留已发布的数据格式和各入口的输出行为。[ADR-010](decisions.md#adr-010--proactive-持有摘要连接选择与审批验证)

- 第十一批加入 TypeScript 到真实 Go HTTP 的回环契约测试。先复现 `events: null` 和完成结果字段声明的偏差，再修正客户端边界。CI 验证活跃审批、三种终止事件、按游标回放、回放过期和两种传输的错误元数据。[ADR-011](decisions.md#adr-011--用真实-http-服务验证客户端协议)

- 第十二批移除草稿的 React 双份状态。先复现自动建会话时丢失新输入、晚到回执清除另一会话草稿，并按复审结果覆盖空白字符编辑。三个故障均有红绿验证，首次建会话、发送失败和切会话恢复继续通过。[ADR-012](decisions.md#adr-012--草稿更新绑定会话-id)

- 第十三批将任务工作区绑定归入 scheduler，由手动和 daemon 共用。基线复现手动执行忽略已有 ID 和旧目录，绑定缺失也继续在调用者目录运行。迁移后验证两入口创建的会话头、手动运行的模型上下文、旧任务回退和同名 ID 的拒绝行为。[ADR-013](decisions.md#adr-013--定时任务定义拥有工作区绑定优先级)

- 第十四批统一启动资源开关。移除 bootstrap 的技能转发、daemon 日志包装和重复的日志级别测试。架构门禁先报告两个分散的环境读取，迁移后通过。禁用技能对错误发现路径无访问，日志环境值与 JSON 输出有运行验证。[ADR-014](decisions.md#adr-014--启动开关由对应资源所有者解释)

- 第十五批删除只由自身测试调用的 scheduler 旧目录过滤。替代测试在删除前后都验证共享存储中的两种绑定任务参与最早触发时间计算，并各自完成派发。稳定 ID 工作区解析保留在 Job 与执行器边界。[ADR-015](decisions.md#adr-015--调度循环按共享任务存储派发)
