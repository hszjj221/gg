# 架构治理

本目录记录开发者治理基线，面向并行工作者。产品架构和功能契约见[架构](../architecture.zh-CN.md)与[Core + 第一方插件](../core-plugin.zh-CN.md)。历史[架构加固计划](../superpowers/plans/2026-10-20-architecture-hardening.md)用于追溯旧问题，当前实现和测试决定条目是否仍成立。

- [基线依赖图与状态所有权](baseline.md)
- [架构决策](decisions.md)

## 进度

| 批次 | 状态 | 结果或验收 |
| --- | --- | --- |
| 基线 | 已建立 | 基于 `a8c6300`。`make check` 通过。UI 安装、类型检查、22 个测试、Web 和 daemon sidecar 构建通过。文档站 7 个脚本测试通过。 |
| G01 组成根边界 | 已完成 | daemon 通道锁归 `daemon/instance`。CLI 不再依赖 daemon 组成根或传输层。全模块导入检查、两种锁状态下的 CLI 警告、独立复审、`make check`、相关 race 与 Windows/Linux 交叉构建均通过。 |
| G02 flock 所有权 | 已完成 | 删除 scheduler 和 daemon 的平台 flock 副本。全量 Go、相关 race、Windows/Linux 交叉构建与独立进程锁竞争通过。scheduler 底层错误文案现在包含共享文件锁上下文。 |
| G03 私有文件替换 | 已完成 | 七个存储包的十处完整私有快照写入统一迁移。保留格式、权限及原有锁边界。验证旧临时路径冲突、rename 失败清理、调度 claim 恢复、全量 Go、相关 race 与 Windows/Linux 交叉构建。 |
| G04 UI 连接与列表 | 已完成 | 工作台等待初始会话和活跃 run，只有当前连接、刷新及桌面 bridge 可提交结果。六项回归、独立复审、Node 24 全部 28 个测试、类型检查、Web 和 daemon sidecar 构建通过。 |
| G06 Proactive 审批检查 | 已完成 | 共用 Gmail 草稿和发送审批样例，删除 app 策略工厂，导入约束限制依赖方向。保留 demo 尽力输出和 digest 写入错误传播。全量 Go、相关 race 及独立复审通过。 |
| G05 客户端协议契约 | 已完成 | 客户端握手归 API。使用真实 daemon 和本地模型替身验证 RPC、SSE 回放、错误码及完成事件类型。Node 24 的 29 项客户端测试、协议测试、类型检查、Web 和 sidecar 构建通过。 |
| G07 配置与缓存 | 已完成 | Config 统一嵌入端点优先级，KB 索引持有兼容规则，媒体缓存和 STT 使用解析后的同一配置。全量 Go、相关 race、Windows/Linux 交叉构建及独立环回 CLI/工具验证通过。 |
| G08 工具链与文档站 | 已完成 | 发布清单决定站内链接。完整站点构建消除 14 个基线死链，独立验证两种语言的错误链接仍会失败。Go CI 调用 `make check`，文档 CI 检查 8 个脚本测试及 18 个页面。 |
| G09 会话 profile 校验 | 进行中 | 应用校验一次，JSON-RPC 保留数字错误码、原文案及空 data 契约。 |

## 优化任务池

每项变更独立提交。按真实调用方和兼容契约确定迁移范围，在同批删除旧实现。新边界用窄依赖检查或对外契约测试约束。

| 编号 | 优先级 / 状态 | 证据与验收 |
| --- | --- | --- |
| G01 | P1 / 已完成 | `cliapp/job.go` 仅为存活探测引入 daemon 组成根。迁移进程锁与探测的共同所有者，固定允许导入组成根的入口。 |
| G02 | P1 / 已完成 | `scheduler`、daemon 实例与 `filelock` 各有平台 flock 实现。保留 scheduler 阻塞、实例锁非阻塞、空闲/被占用判定和非 Unix 行为，验证旧进程之间仍协作。 |
| G03 | P1 / 已完成 | `artifact`、`library`、`connector` 有同构的私有文件替换实现，`workspace` 也执行相同写入协议。按临时文件、写入、关句柄、rename 与失败清理逐项确认并迁移。独立审计 session journal 的追加协议和工具文件写入的元数据保留。 |
| G04 | P1 / 已完成 | `App.tsx` 管理连接、会话、草稿、事件、审批和视图。先用现有 JSDOM 测试覆盖异步交错，再将需要一致提交的状态收敛到同一所有者。 |
| G05 | P2 / 已完成 | Go 和 TS 各有协议版本、方法名及 DTO。清点 Web/stdio 基线，区分服务端版本、客户端能力和线格式，考虑可由 CI 执行的跨语言契约。 |
| G06 | P2 / 已完成 | CLI demo 和 digest 复制了 Gmail 草稿/发送的审批检查。让 `proactive` 共用检查，保留交互与无人值守应答策略，移除 `app` 中只转发构造和参数校验的工厂。 |
| G07 | P2 / 已完成 | KB 的 CLI 和工具端各计算嵌入 URL 与旧索引兼容；媒体缓存从原始字段重算配置与目录。用解析后的配置和索引方法替换平行规则。 |
| G08 | P1 / 已完成 | 本地 Go 与 CI 命令分散，文档站构建发现 14 个基线死链。链接从发布清单判断站内或源码目标，并将完整构建纳入 CI。 |
| G09 | P2 / 进行中 | `session.create` 在线协议和 app 各验证一次 profile。共享应用错误映射，保留 Go 调用、旧 profile 继承和 RPC invalid params 契约。 |

## 待确认的重大变更

- 通用 Channel 或 Policy SPI、对外插件生态及 coding/personal 物理拆分。沿用已有 C3、P4 决策，真实用例证据进入任务池。
- 持久化格式、旧 workspace/job/session 文件迁移和对外 RPC 语义改变。当前工作以线格式和行为兼容为验收条件。
- 审批默认值、授权范围、网络入口以及锁协议跨平台变化。先固化当前契约，涉及产品或运行策略选择时独立记录。

- 文档站依赖升级。审计报告 Vite 5.4.21 有高严重度问题，当前依赖树 `npm audit` 没有自动修复。升级需验证 VitePress 与 Mermaid 插件兼容及站点发布结果。产品 UI 的独立依赖树通过审计。
