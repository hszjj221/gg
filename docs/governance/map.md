# 架构与状态所有权

勘察基线为 `origin/main@a8c6300`（协议 1.5）。运行时设计见 [架构](../architecture.zh-CN.md)，既有决策见 [Core + 第一方插件](../core-plugin.zh-CN.md) 和 [个人助手](../personal-agent.zh-CN.md)。本图记录代码所有权、依赖和改动时应验证的边界。

```mermaid
flowchart LR
    CLI["gg / cliapp"] --> App["app.Service / Runtime"]
    CLI --> PID["pidfile"]
    Desktop["Electron 主进程"] --> Daemon["ggd / daemon"]
    Desktop --> Web["共享 React UI"]
    Web --> HTTP["HTTP + SSE"]
    Daemon --> HTTP
    Daemon --> Stdio["stdio"]
    HTTP --> RPC["JSON-RPC"]
    Stdio --> RPC
    RPC --> App
    Daemon --> PID
    Daemon --> Scheduler["scheduler"]
    Daemon --> Telegram["telegram"]
    Daemon --> Digest["proactive"]
    CLI --> Scheduler
    CLI --> Digest
    Telegram --> App
    App --> Runner["agent"]
    App --> Session["session"]
    App --> Registry["ToolProvider registry"]
    Registry --> Adapters["tools / MCP / first-party connectors"]
    Runner --> Provider["OpenAI-compatible provider interface"]
    PID --> Lock["filelock"]
    Scheduler --> Workspace["workspace.Registry"]
    App --> Workspace
    Scheduler --> Lock
    Workspace --> Lock
```

图中 provider 节点表示 agent 对 `agent.Provider` 接口的调用。CLI 和 daemon 的组装代码通过 `bootstrap` 注入 `internal/provider/openai` 的实现，agent 包不导入实现。

| 概念 | 权威所有者 | 状态与写入边界 |
| --- | --- | --- |
| 应用执行、会话分支与运行 | `app.Service`、`app.Runtime/Manager` | 会话历史由 conversation 持有。Manager 管活动轮次、会话缓存、短操作持有和容量淘汰，冲突只失效匹配的实例。Run 持有结果、审批和有限事件回放。 |
| 模型请求和工具循环 | `agent.Runner`、`provider/openai.Client`、`contextmgr` | Runner 持有一次执行的工具调度和 transcript。Provider 持有 SSE 解码、重试和模型 wire 格式。应用层持有摘要的写入时机。 |
| 会话持久化和身份 | `session.Store`、`FileRepository` | JSONL v3 记录、分支 head、旧版本迁移、会话 ID、尾部恢复及跨进程写租约。其他进程持有租约时，未缓存的会话通过同一 codec 投影视图。 |
| 工作区 | `workspace.Registry` | 本地注册表和绑定的稳定 ID。CLI 与 daemon 使用注册事务的快照，应用 runtime 持有按工作区分配的服务缓存。 |
| 配置与 Profile | `config.Resolve`、`config.ParseProfile` | 文件、环境变量和启动参数在入口解析。应用 registry 负责 profile 能力选择，prompt 负责系统指令。P4e 创建会话的覆盖项按已发布行为只存内存。 |
| 权限与身份 | `agent` 审批 pipeline、`standingauth`、各入口 approver | 工具描述风险及后果，核心执行门禁。standing grant 的存储、匹配和审计在 standingauth。HTTP Bearer 和 Electron IPC 是独立的客户端访问边界。 |
| 定时与主动行为 | `scheduler`、`proactive` | scheduler 持有任务定义、工作区绑定规则、调度时间和运行记录。proactive 持有本地摘要决策和数据读取。手动和 daemon 的 agent firing 仍有各自的宿主编排。 |
| 画像、记忆、知识库 | `userprofile`、`memory`、`kb` | 用户画像和项目/全局记忆由各自存储读写；KB 保存索引和嵌入信息。provider 收到的是应用构造的快照。 |
| 文档产物与文件库 | `artifact`、`library`、`app.PublishArtifact` | 各自维护元数据。应用发布流程负责版本检查及失败补偿。Runtime 解析产物和文库目录，API 和会话工具使用同一产物配置。发布按已解析目录打开文库。 |
| 连接器、媒体和外部交互 | `connector`、`connector/google`、`mcp`、`browser`、`media`、`telegram` | OAuth token 及刷新归连接器。工具资源所有者管理每会话 MCP、Chromium 和媒体客户端的生命周期。WebSocket 拨号在成功升级后交出连接所有权，browser.Session 负责 Chromium、CDP 连接和临时目录的回收。Telegram 持有轮询偏移与会话映射。 |
| 客户端协议 | `transport/jsonrpc`、`httpapi`、`stdio` | Go 定义协议方法、DTO 和错误。TS 维护消费端类型及 RPC/SSE 传输，UI 门禁通过回环用例验证两端契约。 |
| 客户端交互与布局 | `ui/src/App.tsx`、`transport.ts`、`Artifacts.tsx`、`Markdown.tsx`、`styles.css` | App 持有当前会话镜像、连接、明确选择和每会话的改名写入顺序，useSessionList 管理侧栏列表的读取顺序、后台刷新和刷新错误，useLiveRun 管理实时流与审批，useSessionDraft 管理按会话 ID 持久化的输入。浏览器 storage 同时保存本地偏好。Electron 主进程持有本地 daemon 生命周期和 IPC。 |
| 日志、构建与文档 | `runlog`、`Makefile`、GitHub Actions、各自的 npm scripts | runlog 负责 `GG_LOG_LEVEL` 与宿主的 JSON 日志，skills 负责发现及禁用开关。UI 与文档站独立构建，文档站同步明确列出的双语源文件。 |

## 技术方案及兼容边界

- 运行与发布用 Go、React/Vite、Electron 和 VitePress。Linux/macOS 是运行验证目标，Windows 当前只交叉编译；官方 MCP Go SDK 与 cron 为宿主集成依赖。
- 本地数据沿用 JSON、JSONL、Markdown 和普通文件。atomicfile 负责同目录原子替换，数据所有者管理追加、独占创建和跨文件补偿。
- `filelock` 负责 OS advisory flock，`pidfile` 负责 daemon 独占及存活探测。session 有跨平台 O_EXCL 租约与历史恢复规则，workspace 文本工具还有进程内路径锁。这三种锁覆盖不同对象和生命周期。
- 核心及传输 DTO 有各自可见范围。外部 HTTP、stdio、Telegram、Google、MCP、Chromium 的重试和取消策略按操作的幂等性验证。
- README、使用说明和协议文档是对外契约线索。已知偏离与待确认事项见[任务池](backlog.md)。

## 获取完整的 Go 直接依赖图

上图是执行路径。以下命令基于当前 checkout 列出每个包的所有仓库内直接生产依赖。对于平台相关变体，可分别指定 `GOOS=linux`、`GOOS=darwin` 或 `GOOS=windows`。

```sh
go list -f '{{.ImportPath}} {{join .Imports " "}}' ./... |
  awk -v prefix="$(go list -m)/" '{
    printf "%s:", substr($1, length(prefix) + 1)
    for (i = 2; i <= NF; i++) {
      if (index($i, prefix) == 1) printf " %s", substr($i, length(prefix) + 1)
    }
    printf "\n"
  }'
```

依赖检查从 Go 源码读取允许的结构，覆盖当前平台之外的 build tag。检查绑定了核心/构建适配器方向及 flock、文件替换的所有权，测试由 `make check` 和 CI 执行。
