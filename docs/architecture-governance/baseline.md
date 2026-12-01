# 依赖与状态基线

基线为 `a8c6300`。下表记录生产 Go 包之间的直接依赖，覆盖 `go list ./...` 在 macOS 上列出的包。Go 编译器禁止循环，Windows 交叉编译和 Linux/macOS 测试由 CI 覆盖平台入口。名称省略 `internal/` 前缀。横线表示仅有标准库或第三方依赖。

| 包 | 直接仓库依赖 |
| --- | --- |
| cmd/gg | cliapp |
| cmd/ggd | daemon |
| agent | runlog |
| app | agent, artifact, browser, config, connector, connector/google, contextmgr, kb, library, mcp, media, memory, proactive, runlog, session, skills, standingauth, tools, userprofile, workspace |
| artifact | filelock |
| bootstrap | app, config, provider, session, skills |
| browser | browser/ws |
| browser/ws | — |
| cli | config |
| cliapp | agent, app, artifact, bootstrap, browser, cli, config, connector, connector/google, daemon, kb, library, media, memory, proactive, runlog, scheduler, session, standingauth, tools, userprofile, workspace |
| config | media, memory, userprofile |
| connector | filelock |
| connector/google | connector, filelock |
| contextmgr | agent, config |
| daemon | agent, app, artifact, bootstrap, config, library, media, proactive, runlog, scheduler, telegram, transport/httpapi, transport/jsonrpc, transport/stdio, workspace |
| filelock | — |
| kb | — |
| library | filelock |
| mcp | agent |
| media | — |
| memory | — |
| proactive | agent, config, connector, connector/google, standingauth, tools |
| provider | agent, config, provider/openai |
| provider/openai | agent, runlog |
| runlog | — |
| scheduler | agent, config |
| session | agent |
| skills | — |
| standingauth | agent |
| telegram | agent, app, media |
| tools | agent, artifact, browser, connector/google, kb, media, memory, runlog, workspace |
| transport/httpapi | app, transport/jsonrpc |
| transport/jsonrpc | app, config |
| transport/stdio | transport/jsonrpc |
| userprofile | — |
| workspace | filelock |

两种二进制入口共享应用和 agent 核心。CLI 直接调用 Go 用例，Web 与 Electron renderer 共享 React 客户端，经 HTTP JSON-RPC 发请求，经 SSE 订阅实时事件。stdio 与 HTTP 复用方法分派。Electron main 管子进程和 IPC，preload 暴露有限 bridge。文档站由 VitePress 从仓库 Markdown 同步，独立于产品 UI。

## 状态和契约所有权

| 状态或契约 | 当前权威和读写方 |
| --- | --- |
| 会话、分支、模型与摘要 | `session` 定义 JSONL v3、旧版读取、投影、写入与租约。CLI 与 daemon 经 `app.NewSessionService` 恢复状态。 |
| 打开的会话、run、审批和事件 | `app` 的 Service/Manager/Run 管内存生命周期、并发 turn、事件回放。HTTP/SSE 和 stdio 序列化应用状态。 |
| 工具、策略和授权 | `agent` 执行工具和审批语义，`app` 注册能力与接入授权，`standingauth` 持久化和匹配 grant。CLI 终端、daemon run、scheduler、Telegram 提供各自应答策略。 |
| 环境、配置和身份 | `config` 解析用户配置、环境和 profile。各组合根传入命令参数。OAuth callback、令牌与刷新属于 `connector` 和 `connector/google`。HTTP token 与 Origin 规则归 `transport/httpapi`，Electron token 由 main 管理。 |
| 工作区、指令、skills、个人上下文 | `workspace` 管工作区注册与项目路径，`skills` 管发现，`userprofile` 解析 USER.md，`memory` 管文件格式、迁移和检索，`app` 排列注入优先级，`contextmgr` 管上下文裁剪。 |
| 定时任务、执行记录、通道 | `scheduler` 管 jobs/runs 文件、调度与去重。daemon 把 job 映射到本地 digest 或 app run，管理通道状态和单实例锁。`telegram` 管偏移和会话路由。 |
| 生成物、文件集、知识索引 | `artifact` 和 `library` 各管理自己的记录；`app.PublishArtifact` 负责跨库发布与补偿。`kb` 管向量索引格式、构建与检索。 |
| 外部资源和缓存 | `app` 管会话工具资源及 provider 降级状态；`browser` 管 Chromium/CDP；`mcp` 管 server 连接；`provider/openai` 管模型协议；`media` 管媒体外部接口。 |
| 类型、错误和可观测性 | `agent` 定义模型/工具契约；`app` 定义 DTO、应用错误和退化；`transport/jsonrpc` 定义线格式、版本与错误映射；`runlog` 在执行链传播结构化日志。 |
| Web/Electron 客户端 | Go daemon 是会话与执行状态来源；`ui/src/App.tsx` 持有连接与派生 UI 状态。草稿/选择在 sessionStorage，侧栏设置在 localStorage。`transport.ts` 管 RPC、事件解码与重连，`types.ts` 描述客户端消费的线类型。 |
| 样式和展示 | `ui/src/styles.css` 管 React 产品 UI，`Icons.tsx` 管内置图标，`Markdown.tsx` 管消息和 Markdown artifact 渲染。文档站有独立主题与构建流程。 |

## 技术路径与偏离

- 构建：Go 1.26、Make 和 GitHub Actions，Web 为 React/TypeScript/Vite，桌面为 Electron，文档为 VitePress/Mermaid。Go 使用 `go test`，客户端使用 Node/JSDOM。CLI/Web/Electron 共享行为需跨入口测试。
- 存储：本地 JSON、JSONL、Markdown、产出物版本文件、向量索引。通用 flock、daemon 非阻塞 flock、scheduler flock 和 session 的 O_EXCL 租约并存。session 的跨平台租约、转移和乐观校验有独立兼容要求。
- 原子替换：artifact、library、connector、workspace、scheduler、Telegram、standingauth 等各自管理临时文件。优先查验语义相同的写入，保留特定并发、流式或清理契约。
- 错误和重试：app/RPC 错误码、provider 响应、OAuth 401、SSE 重连、Telegram 轮询、scheduler 诊断各有事件语义。按错误所属边界治理。
- 已落地的归一：`bootstrap` 组装工厂、`app.NewSessionService` 状态恢复、`app.PublishArtifact` 跨库发布、注册表 profile 启用列表及统一 runner 审批。治理项见[任务池](README.md#优化任务池)。


## 本轮后的依赖变化

- `cliapp` 改为依赖 `daemon/instance`，`daemon` 也使用该通道锁的所有者；`daemon/instance` 和 `scheduler` 共用 `filelock`。
- `artifact`、`connector`、`kb`、`library`、`scheduler`、`telegram` 和 `workspace` 共用 `atomicfile` 写入完整的私有快照。
- `app` 去除对 `proactive` 的依赖，直接入口是 `cliapp` 与 `daemon`；JSON-RPC 仅依赖 `app` 处理会话业务输入。
- `internal/architecture` 是 CI 执行的生产源码约束测试，检查组装根依赖、proactive 调用关系、JSON-RPC 输入归属和 flock 所有权。
