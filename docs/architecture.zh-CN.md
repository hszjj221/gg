# gg 架构

`gg` 把产品行为收敛到可复用的 Go 核心里，每个界面都只是适配器。CLI、Web、Electron 客户端因此共享会话语义、并发规则、审批处理和工具执行。

[Core + 第一方插件方案](core-plugin.zh-CN.md)记录已落地的 C0–C3 阶段：归属文档（C0）、Registry 与 Tool/Connector SPI 及 Google 试点（C1）、profile 启用列表（C2），以及仓库内 browser/media 适配器与 Telegram/proactive 工厂（C3）。Go Core 保留审批/存储/协议不变量与 coding 默认值；第一方插件继续静态链接，第三方能力继续 MCP-first。通用 Channel/Policy SPI 与 C4 外部生态仍延后，需要新的项目决策。

```mermaid
flowchart LR
    CLI[gg CLI: one-shot + 按行交互] --> CLIAPP[internal/cliapp adapter]
    WEB[React Web] --> HTTP[HTTP + SSE transport]
    DESKTOP[Electron] --> HTTP
    CLIAPP --> CORE[app Service]
    HTTP --> RPC[JSON-RPC handler]
    RPC --> WORKSPACE[app Workspace + Manager]
    WORKSPACE --> CORE
    CORE --> AGENT[agent/provider/tools]
    CORE --> REPO[session Repository]
    REPO --> JSONL[(JSONL session files)]
```

## 包职责

| 包 | 职责 |
| --- | --- |
| `internal/app` | 应用用例：会话操作、轮次执行、运行生命周期、审批、事件回放，以及传输层安全的 DTO。 |
| `internal/session` | JSONL 持久化、会话树重建、迁移、持久化的分支 head、跨进程写锁、冲突检测，以及按稳定会话 ID 查找仓库。 |
| `internal/agent` | provider 主循环、工具调用、审批、流式 agent 事件。 |
| `internal/transport/jsonrpc` | 稳定的方法名和请求/响应校验。不含 UI 或文件系统策略。 |
| `internal/transport/stdio` | 面向本地子进程的并发换行分隔 JSON-RPC。 |
| `internal/transport/httpapi` | Bearer 保护的 RPC + 可回放的 SSE 事件，供浏览器部署。 |
| `internal/daemon` 与 `cmd/ggd` | 配置、provider、仓库、工作区、传输层的组装根。 |
| `internal/daemon/instance` | 以 `ggd.pid` 锁维护本地通道所有权，由 daemon 启动和 CLI 存活探测共用。 |
| `internal/cliapp` | 只做 CLI 组装（一次性 prompt、按行交互、管理命令）。业务行为委托给 `app.Service`。 |
| `internal/userprofile` | 用户画像（`~/.gg/USER.md`）：加载、解析、渲染 "who you are" 系统块。 |
| `internal/memory` | 结构化记忆存储（`~/.gg/memory/`）：精选 `MEMORY.md`、日常日志 `YYYY-MM-DD.md`、`people/` 和 `groups/` 笔记、旧版 `memory.md` 迁移、日常日志裁剪、关键词检索。 |
| `internal/scheduler` | Cron/单次任务定义、文件锁保护的 JSON 存储（`~/.gg/scheduler/`）、触发循环、无人值守审批策略。daemon 提供 `Executor`；核心除了 approver 类型外绝不 import agent 运行时。 |
| `internal/artifact` | 版本化的 agent 产出物：`~/.gg/artifacts/<id>/` 放 `artifact.json` 加不可变的 `v1.md`、`v2.md`……创建/版本/发布/删除；支持 markdown 和 HTML 类型；owner-only 权限（文件 0600、目录 0700）。版本分配和发布标记用 `artifacts.lock` 上的 flock 串行化。 |
| `internal/library` | 用户的精选文件集（`~/.gg/library/`）：扁平文件 + `index.json`（`id`、`name`、`source`、`size`、`added_at`）。接受上传（`Add`）和内存内容（`AddBytes`，artifact 发布时用）。修改用 `library.lock` 上的 flock 串行化；`index.json` 是保留名，冲突检测大小写不敏感。 |
| `internal/filelock` | 跨进程独占文件锁（flock），支持存储用的阻塞锁、daemon 实例用的非阻塞锁；不支持 flock 的平台显式报错。 |
| `internal/connector` | 第三方连接框架：OAuth 2.0 授权码流程（localhost 回调 + PKCE，`state` 防 CSRF）、token 持久化（`~/.gg/connectors/<name>.json`，0600，flock 串行化）、按需刷新。 |
| `internal/connector/google` | 第一个 provider：Gmail（搜索/读/发）和 Google Calendar（查/建）走纯 `net/http`；自动刷新 transport，401 重试一次。Scope：`gmail.readonly` + `gmail.send` + `calendar.events`。 |
| `internal/tools` | 内置 agent 工具实现，包括电脑操作工具（`computer.go` 加各 OS 后端 `computer_linux.go` / `computer_darwin.go`；Windows 和其他 Unix 用 unsupported stub）。信任边界：工具跑在用户自己的 OS 权限下——任何写操作或外部副作用都必须实现 `agent.ApprovalDescriber`，让每次调用都过审批流水线。 |
| `internal/mcp` | 基于官方 `modelcontextprotocol/go-sdk` 的 MCP 客户端：配置（`~/.gg/mcp.json`）、stdio/HTTP 建连、schema 适配、`mcp_<server>_<tool>` 工具桥。信任边界：server 是第三方代码——stdio 子进程只继承最小环境，每个 MCP 工具都走 approval，建连或 list 失败的 server 在 `Service` 生命周期内被跳过。 |
| `ui/src` | 共享 React UI；Web 与 Electron 共用同一份 HTTP transport。 |
| `ui/electron` | 原生窗口、工作区选择和 sidecar 生命周期：以 `--http` + 每次启动随机 token 拉起 `ggd`，只把 endpoint、token 和工作区标签经窄而上下文隔离的 bridge 交给 renderer。 |

依赖指向内层：UI 和传输层依赖应用用例；应用层依赖 agent 和持久化抽象；核心绝不 import UI 或网络包。

## 应用组件

日志字段、debug 配置和可复现的长会话基准见[运行诊断与性能基线](diagnostics.zh-CN.md)。

`Service` 是供适配器调用的用例入口，内部组件各自承担明确职责：

| 组件 | 职责 |
| --- | --- |
| `conversation` | 会话与分支状态、轮次串行化、持久化提交；模型和摘要在写入成功后才更新内存。 |
| `turnExecutor` | provider/runner 编排和上下文压缩，不处理传输与命令解析。 |
| `promptBuilder` | 读取个人、项目和 skill 提示词，不创建工具执行资源。 |
| `conversationTools` | 工具能力组装、browser/MCP/media 资源缓存与关闭；`Options.ToolProviders` 可供调用方和测试注入工具注册表。 |
| `NewSessionService` | CLI、daemon 和子会话共享的状态恢复与模型选择规则；显式模型参数优先于持久化选择。 |
| `Run` / `eventReplay` | 执行结果与审批 / 有界事件回放；定时任务和 Telegram 通过 `Run.Await` 等待结果，事件过期不会把成功执行变成失败。 |

`Service` 的所有者负责关闭资源：CLI 延迟关闭，`Manager` 关闭退出缓存的会话，并在停机时取消、等待工作协程。工具定义查询使用临时工具资源所有者，查询后关闭；MCP 的动态定义仍可能需要实际连接。

CLI 与 Runtime 通过 `app.PublishArtifact` 共用版本校验和失败补偿；补偿失败会和原始发布错误一起报告。JSONL 记录共用 `EntryMetadata` 和一个实际载荷，编解码、文件写入和纯会话树投影分别维护，保留现有 v3 的扁平格式。

## 个人层（画像 + 记忆）

`app.SetupPersonal(cfg)` 在每次 CLI 和 daemon 启动时运行，把个人层接入系统提示词：

1. `internal/userprofile`：加载 `~/.gg/USER.md`（`gg init` 创建；文件缺失没关系，失败也绝不阻塞启动），渲染紧凑的 "who you are" 块：名字/称呼、时区、语言、备注。
2. `internal/memory`：确保 `~/.gg/memory/` 存在，把旧版 `~/.gg/memory.md` 迁移成 `memory/MEMORY.md`（旧文件改名为 `memory.md.bak`，已有精选内容时绝不覆盖），裁剪过期的日常日志，给提示词内容做快照。

系统提示词组装顺序（所选 profile 的基础指令之后）：用户画像、精选记忆（`MEMORY.md`）、今天的日常日志尾部（`YYYY-MM-DD.md`），然后是项目指令（AGENTS.md）和 skills。工具面：`memory_add` 接受 `scope=general|daily|person:<name>|group:<name>`（默认 general）；`memory_search` 跨 scope 做大小写不敏感的关键词检索，最多返回 10 条 `path:line: snippet`。记忆关闭时两者都隐藏。

CLI `--profile personal` 设置 `Config.Profile`，选择个人身份、默认 `on-request` 审批、拒绝 yolo、默认 Gmail 草稿。未设置／空值选择 coding；daemon 传输入口保持 coding 默认值。两种 profile 共用后果路由、记忆写入审批和常驻授权：明确 E/M/U 须人工确认或匹配授权，包括 coding 的 `--yolo`／定时任务的 `--allow-all`。参见 [Personal Agent（P4 首个切片）](personal-agent.zh-CN.md)。

`internal/proactive` 增加本地投递的纯函数决定（Summarize／Quiet／Note-only），coding 中禁用，OS 通知关闭。`gg --profile personal proactive demo` 使用假摘要及现有常驻授权／CLI 拒绝路径，不创建真实客户端。它不授权工具调用，也不增加 daemon 触发器。[P4 范围与停止条件](personal-agent.zh-CN.md#p4-范围与停止条件) 明确：仅当 personal 默认策略系统性损害 coding 时才考虑物理拆分。

## 定时任务（cron / 单次）

`internal/scheduler` 拥有任务定义和触发循环；`internal/daemon` 把它接入运行中的 daemon（`ggd`），`gg job ...`（在 `internal/cliapp`）从任意进程管理任务：

1. **存储**：`~/.gg/scheduler/jobs.json`（任务定义，rename 原子写）和 `runs.jsonl`（append-only 运行日志，每行一个 JSON）。所有 `jobs.json` 的读-改-写都用 `jobs.lock` 上的 `flock` 串行化（仅 Linux/macOS），CLI 和 daemon 可以并发改任务。纯读走 `View`，绝不重写文件。状态文件 owner-only（`0600`，目录 `0700`），和会话、记忆持久化一致。
2. **循环**：daemon 在后台跑 `Scheduler.Run(ctx)`（`ggd --no-scheduler` 关掉）。等下一次触发的等待上限 30s，循环睡觉时 CLI 新增/恢复的任务能及时被捡起。每次 tick 先把到期任务的持久化 `NextRun` 往前推，再派发 goroutine，所以长任务不会让循环在同一次触发上打转；上一轮还没跑完又到触发时间的，记一次 "skipped" 并同样推进 `NextRun`。每个任务还有内存级 guard 防止重叠执行。瞬时的存储错误（包括启动时 reconcile 失败）报到 daemon 的 stderr 并重试，不杀循环。
3. **执行**：每次触发在一个新会话（`scheduler/<name>-<timestamp>`）里跑一轮 agent，经 `app.Runtime.StartTurnWithApprover`，可审计、可恢复。任务的 `Timeout`（默认 10m）约束这一轮。任务记录创建时的工作区目录；daemon 只触发工作区和自己一致的任务（工作区跟踪之前建的任务，值为空，哪里都触发）。
4. **审批策略**：`scheduler.UnattendedApprover` 默认拒绝所有走 approval 的工具；建任务时加 `--allow-all` 才放行。危险 shell 命令即使加了 `--allow-all` 也会被拒绝。这里是显式注入——scheduler 绝不依赖 nil approver（runner 会把 nil 当"全放行"）。
5. **重启语义**：cron 任务从当前时间重新排（错过的触发不补）；从没跑过、已过期的单次任务在 daemon 启动时补跑一次。daemon 写 `~/.gg/ggd.pid`，没 daemon 活着时 `gg job add` 会警告。

## Daemon 通道与监管

常驻的 daemon 服务（定时任务调度器、Telegram 机器人）都作为 *channel*，走 `internal/daemon` 里统一的启动路径：

1. **panic 隔离**：每个 channel goroutine、每个 Telegram update 处理、每个 stdio JSON-RPC 请求处理都有 recover，记下堆栈后继续服务——一条坏消息或一个坏请求永远拖不死整个 daemon。panic 的 Telegram update 会被 ack（不再重投），因为对该输入 panic 是确定性的；panic 的 stdio 请求会收到 JSON-RPC `-32603` 内部错误响应（notification 即使 panic 也不回包，保持 response-free）。更深一层也有兜底：panic 的定时任务执行会被记为一次失败的 run 并上报；panic 的 agent turn 会把这一 run 记为失败，而不是拖死 daemon。
2. **存活状态**：运行时失败的 channel 会上报并保持停止（不会拖 daemon 下水）。每个 channel 的状态（`running`/`failed`/`stopped`，含错误和时间戳）由 monitor 跟踪，在已认证的 `GET /health` 接口以 `channels` 字段暴露；未认证的 `/healthz` 保持为纯进程存活探针。
3. **单实例**：`ggd` 在整个生命周期内持有 `~/.gg/ggd.pid` 上的排他 `flock`，且结果是 fail-closed：第二个完整 daemon 会收到 "already running" 并拒绝启动；锁根本建不起来时也拒绝启动，而不是无保护地跑（否则会有重复的定时任务和重复的 Telegram 回复）。起保护作用的是锁本身而不是文件里的 pid，所以崩溃的 daemon 永远不会挡住新实例。唯一的例外是父进程监管的 sidecar（`--exit-on-stdin-eof`，如 Electron 应用）：已有实例持有 channel 时，sidecar 不启动 scheduler/消息 channel、只提供 API 服务，而不是直接启动失败。`~/.gg` 和 pid 文件都是 owner-only（`0700`/`0600`），已存在的路径也会被纠正，和其他状态存储一致。

## Artifacts 与 library

`internal/artifact` 管版本化产出物；`internal/library` 管用户的文件集；两者在发布时交汇：

1. **存储**：`~/.gg/artifacts/<id>/artifact.json`（id、title、type、version、published_version、时间戳）加不可变的 `v<n>.md` / `v<n>.html`，全部原子写（临时文件 + rename）。`artifact_edit` 追加一个完整新版本——绝不做 diff 合并——每个版本都可复现。支持 `markdown` 和 `html` 两种类型；单版本内容上限 1 MiB，artifact 撑不爆 agent 上下文。所有读-改-写用 `artifacts.lock` 上的 `flock`（经 `internal/filelock`）串行化，CLI 和 daemon 并发编辑不会分到同一个版本号。`List` 永远返回非 nil 切片，空库时 JSON 调用方看到 `[]` 而不是 `null`。
2. **Agent 工具**：`artifact_create(title, type, content)` 和 `artifact_edit(artifact_id, content)`，store 打开时经 `app.toolProviders` 的 `artifact` 条目注册。两者都实现 `ApprovalRequest`（title/type/size 加修改前后内容预览），因为它们写工作区之外；无人值守审批器默认拒绝，除非任务开了 `--allow-all`。
3. **发布**：`gg artifact publish <id>` 和 Web 的 Publish 按钮（JSON-RPC `artifact.publish`）走同一条 `app.PublishArtifact`：先把最新版本的字节存进 library（`library.AddBytes` → `~/.gg/library/<slug>.<ext>`，source `artifact:<id>`），再推进 artifact 的 `published_version`。调用方读和标记之间 artifact 出了新版本时，`Store.Publish(id, expectedVersion)` 报 `ErrVersionChanged` 拒绝——半存的 library 拷贝删掉，调用方重试，而不是记一个字节从没存过的 published 版本。
4. **Library**：`gg library add <path> [--name]` 把普通文件（≤ 50 MiB，按实际拷贝字节数算，不看拷贝前 stat）拷进 `~/.gg/library/`，命名防冲突；`index.json` 是唯一真相，原子更新。命名冲突大小写不敏感检测（macOS 默认文件系统大小写不敏感），`index.json` 是保留名会被拒绝，上传永远盖不掉也删不掉索引。所有修改走 `library.lock` 上的 `flock`，并发添加不会抢到同一个名字或丢条目。`library list|remove|path` 按 id 或大小写不敏感的 name 管理条目。
5. **Web**：`artifact.list` / `artifact.get` / `artifact.publish` 走现有 JSON-RPC 传输；`system.info` 广告 `artifact` 能力，Web 客户端只在连上的 daemon 报告该能力时才显示 Artifacts 页签。React Artifacts 页签用 `marked` 渲染 markdown，HTML 放在 `<iframe sandbox="">` 里（不执行脚本）。阅读器永远显示最新版本（发布后加的草稿也看得见）；`publishedVersion < version` 时出现 Publish 按钮。信任边界：artifact 内容来自本地用户自己的 agent 或文件，和聊天记录同等信任。

## 运行时模型

- `Runtime` 按稳定 ID 打开会话，绝不把会话文件路径暴露过网络边界。
- `Manager` 拥有打开的会话服务。不同会话可以并发跑，一个会话同时只允许一轮。不活跃会话按 LRU 驱逐，已完成的 run 按数量和时间过期。
- 每轮有一个 run ID。事件带单调递增序号，在有界保留窗口内可通过 `run.wait` 或 `/events` 回放。SSE 帧带序号和 idle 心跳，Web 客户端可以指数退避重连、从上一个事件续。掉队太多的客户端收到 `event_history_expired`，重载会话快照。
- `run.active` 和 `run.get` 暴露可重连的 run 状态，包括保留的序号窗口和待审批。Web 和 Electron 客户端重载后打开上次选中的会话、重新 attach 到它的 active run。
- 工具审批是异步的：`approval_requested` 事件暂停工具，`run.approve` 放行。取消和 steering 走同样的 run/session 边界。
- fork 和 clone 创建独立的 service 和 store。checkout 写一条 `head` 记录，重启后选中的树位置还在，即使没发新消息。
- JSONL 写用短生命周期的跨进程 lease 加乐观 head 校验。写过期了的 CLI 或 daemon 收到 `session_conflict`，而不是悄悄把分支交错写进同一个文件。

## 公开 JSON-RPC 接口

传输无关的方法：

- `system.info`：gg 协议版本和能力协商；同时报告 `degradedProviders`——
  最近一次构建失败的工具能力及其原因（协议 1.3 新增，健康时省略）。
  Provider 区分"预期禁用"（未装 Chromium、未连接 Google、无 MCP 配置）
  与"运维失败"（store 打不开、MCP server 连不上）：只有后者会被记日志
  并上报。所有 session 把失败和恢复都上报到同一个 workspace 级注册表，
  任意 session 的一次成功构建就能清除该 provider 的 degraded 状态。
  原因在发给客户端前会脱敏（home 目录替换为 `~`），完整错误保留在
  daemon 日志中
- `session.list`、`session.create`、`session.open`、`session.get`、`session.rename`
- `session.action` 带 `tree`、`fork` 或 `clone`
- `run.start`、`run.wait`、`run.get`、`run.active`、`run.cancel`、`run.approve`、`run.steer`
- `artifact.list`、`artifact.get`、`artifact.publish`

stdio 每行一个 JSON-RPC 对象，支持并发请求（等审批时另一个请求必须能进）。HTTP 在 `POST /rpc` 接受 JSON-RPC；`GET /events` 以 SSE 流式推送 run 事件。HTTP 模式要求 Bearer token，默认只绑 loopback，除非显式 `--allow-remote`。打包后的 Electron renderer 从 `file://` 加载（origin 为 `null`），因此 daemon 对 `null` 和 loopback `http(s)` 来源的 CORS 预检（`OPTIONS`）在 bearer-token 鉴权之外直接应答；token 仍是真正的鉴权边界。线格式保持 JSON-RPC 2.0；`system.info.protocolVersion` 独立给 gg 方法、事件、DTO 和稳定应用错误码做版本。

## 客户端边界

React 应用依赖一个小 `Transport` 接口。`HttpTransport` 经带 Bearer <redacted> 的 HTTP 与 `ggd` 通信（POST `/rpc` + SSE `/events`），Web 与 Electron 共用。桌面端由 Electron 主进程以 `ggd --http 127.0.0.1:<端口> --token <随机> --exit-on-stdin-eof` 拉起，只把 endpoint、token 和工作区标签暴露给 renderer；renderer 拿不到 Node.js。sidecar 的 stdin 是一条主进程持有的控制管道：父进程异常退出、没走 `before-quit` 清理（崩溃/SIGKILL）时，stdin 到达 EOF，daemon 自行退出，不会变成拿着丢失 token 和端口的孤儿进程。

CLI（`gg -p`、脚本模式、管理命令）有意不做成 thin client：它经 `internal/cliapp` 在进程内直接运行 agent，从不经 HTTP 连 `ggd`。好处是无 daemon 也可用、延迟更低、对脚本友好；代价是同一份 agent 逻辑存在两条执行路径（进程内 vs. `ggd` 承载的 Web/Electron）。这是已知取舍，不是疏漏：只有当两条路径出现可观测的行为漂移时，才把 CLI 收敛到 HTTP 传输上。

## 扩展规则

加行为时：

1. 用例和测试放 `internal/app`。
2. 持久化改动走 `session.Repository`。
3. 客户端需要时才暴露传输无关的方法/事件。
4. Web 或 Electron 特有的策略留在各自 adapter。
5. 文件路径、provider 密钥、不受限的 IPC 不进公开 DTO。
6. 新 agent 能力做成 `ToolProvider` 条目、MCP server 声明或 skill——绝不写中央 if/else 链。写操作或外部副作用要实现 `agent.ApprovalDescriber`，让无人值守审批器默认拒绝。
7. 平台/环境相关的工具经 `Available`/`Build` 降级，不可用时绝不广告；`ToolCapabilities()` 永远从 registry 推导。
8. 外部代码和提示词内容（MCP server、skill）跑在最低信任级：清洗过的子进程环境、approval-gated 的工具、fail-skip 而不是 fail-fatal。

这样未来的移动客户端、远程 Web 部署或另一种终端 UI 都只是再一个 adapter，而不是再实现一遍 agent。

### 添加 agent 工具

工具由 `ToolProvider` 注册表（`internal/app/toolregistry.go`）每轮组装：每个 provider 的 `Build` 返回一个能力的工具，返回 nil 切片或报错就把该能力降级为不存在，不影响其他。要加工具：

1. 在 `internal/tools`（或该能力自己的包）实现 `agent.Tool`。
2. 在 `toolProviders` 里新增或扩展一个 `ToolProvider` 条目——绝不写中央 if/else 链。
3. 工具做写操作或外部副作用就实现 `agent.ApprovalDescriber`，让每次调用都过审批流水线（无人值守审批器默认拒绝 approval-gated 的工具，除非任务 opt in）。

传输层经 `app.ToolCapabilities()` 广告能力，它从注册表推导，广告的集合不可能和实际注册的工具脱节。

<a id="mcp-servers"></a>

### MCP 服务器

MCP 的外部工具来自 `~/.gg/mcp.json` 里声明的服务器：

```json
{"servers": {
  "filesystem": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "/data"], "env": {"API_KEY": "..."}},
  "remote": {"url": "https://example.com/mcp"}
}}
```

`internal/mcp` 连接每个服务器（stdio 子进程或 streamable HTTP），把它的工具适配成 `mcp_<server>_<tool>`（清洗成 function-calling 安全的名字，最长 64 字符，冲突加数字后缀）。server 工具永远实现 `ApprovalDescriber`：每个 MCP 调用都走 approval。连接按 `Service` 缓存（一轮会话只 dial 一次），`Service.Close` 时回收。建连或 list 失败的服务器在 Service 生命周期内被跳过，一个坏服务器拖不慢每一轮。stdio 服务器只继承最小环境（PATH/HOME 加服务器自己的 `env`），父进程环境绝不整份透传。

### Skills

Skills（`internal/skills`）是第三层扩展：markdown playbook，从项目 skill 根和 `~/.agents/skills` 加载，模型按需读。skill 只加知识和流程，不加代码执行——agent 用现有工具面执行 skill 步骤，审批策略继承所用工具的。信任边界：skill 是来自仓库或用户自己文件的提示词内容；第三方 skill 文本按不可信的提示词输入对待。

### 扩展层级

三层，按信任从高到低：

1. **内置 provider**（`internal/app/toolregistry.go`）：编译进 gg，每轮构建，前置条件缺失（没装 Chromium、Google 没连接）或平台不支持时经 `Available` 门降级为不存在。写操作和外部副作用实现 `agent.ApprovalDescriber`。现成例子：电脑操作工具——`internal/tools/computer.go` 加各 OS 后端；Windows 和其他 Unix 上这个能力既不构建也不广告。
2. **MCP 服务器**（`~/.gg/mcp.json`、`internal/mcp`）：外部进程暴露工具为 `mcp_<server>_<tool>`；永远走 approval；连接按 `Service` 缓存；坏服务器被跳过，绝不致命。
3. **Skills**（`internal/skills`）：模型按需读的 markdown 流程；不跑新代码；审批来自步骤所用的工具。

**有意的决策——browser 导航需要审批。**`browser_navigate` 需要用户审批：审批提示里展示的 URL 会先过 SSRF 防护（拒绝云元数据、localhost、内网等非公开目标），Chromium 建连前用户再确认一次确切目的地。收紧的原因是 SSRF 防护只检查*初始* URL——Chromium 会自己跟随重定向和页面子资源，光靠初始 URL 检查挡不住内网目标。`browser_read` 和 `browser_screenshot` 仍豁免：它们只操作用户已批准的页面，不会触发新的导航。残留风险：(1) 批准后的重定向仍可能打到内网（Chromium 跟随重定向时不再复查）；(2) 上下文里的数据可以拼进 URL 带出去——已接受，机密本来就不该不设防地躺在 agent 上下文里。只对导航（而不是每次读取）加审批，自主调研依然可用：一次审批打开页面，后续读取不再打扰。

`app.ToolCapabilities()` 从注册表推导广告集合，客户端永远看不到建不出来的能力的工具。

## 安全模型

工具以当前用户的权限运行。写操作和其他副作用要过审批。agent runner 里的 nil approver 不再表示放行：它会退回 `agent.DefaultApprover`，没有人能应答时拒绝 `dangerous` 和 `confirm` 风险，普通调用和只读调用仍然执行。CLI 会显式传入 approver；`--approval auto` 不再使用 nil approver。

### 审批模式

CLI 策略在 `internal/cliapp`，覆盖一次性 prompt（`gg -p` 和 `gg <prompt>`）以及按行交互模式。

| 模式 | 有终端 | 其他需要审批的工具 | 危险 `bash`，以及风险检查要求确认 |
| --- | --- | --- | --- |
| `auto`（默认） | 询问 | 拒绝，并说明可以用 `--yolo` 或 `--approval on-request` | 有终端就询问，否则拒绝 |
| `on-request` | 询问；没有终端时进程直接退出 | 同上 | 询问 |
| `yolo`（`--yolo` 或 `--approval yolo`） | 不询问直接放行 | 不询问直接放行 | 有终端就询问，否则拒绝 |
| `never` | 不询问直接放行 | 不询问直接放行 | 拒绝（这个模式从不询问） |

"有终端"指 stdin 和 stderr 都是终端，行内提问实际用得到它们。明显只读的 `bash` 命令在所有模式下都不询问。`edit`、`write` 和其他需要审批的工具都不是只读。写到工作区 agent 目录（`.gg/agent/`）仍像以前一样预先放行。

传输客户端传入 `requireApproval:false` 不会关闭安全策略：没有人类 approver 时，被分类为 `dangerous` 或 `confirm` 的调用仍会被拒绝，和无人值守的定时任务完全一致。

Web 和桌面客户端继续用 daemon 的 `runApprover`：界面上询问，没人回答不会变成放行。这包括只读 `bash` 和模型判定可运行的命令，界面上的 approver 不按 risk 特殊放行。定时任务用 `scheduler.UnattendedApprover`（默认拒绝，`--allow-all` 才放行，危险 `bash` 和风险检查要求确认的命令仍然拒绝）。

### 命令分类

`tools.ClassifyCommand` 在 approver 之前给每条 `bash` 命令打标签。标签和原因写在 `agent.ApprovalRequest` 的 `risk`、`riskReason` 上，并出现在审批详情里。

- **只读**（`ls`、`cat`、`head`、`tail`、`grep`、`rg`、不带 `-exec`/`-delete` 的 `find`、不带前置 `-c`/`--config-env` 且不带 `--ext-diff`/`--textconv` 的 `git status`/`diff`/`log`/`show`、`go version`/`env`、仅 `-mod=readonly` 或 `-mod=vendor` 的 `go list`、只做格式化或解析的 `date`，以及一小份其他查看类命令）。不询问。`git -c` 不是只读：`core.fsmonitor` 的值可以是 hook 命令。`go list -mod=mod` 和未约束的 `go list` 不是只读。`date -s`、`date --set` 和位置参数形式的时间戳会改系统时钟，不是只读。
- **危险**。`rm -rf` 指向 `/`、`/*`、`~`、`$HOME`、`/home`、`/Users` 或 `/root`；`rm` 以及其他写到工作目录之外的操作（`>`、`cp`/`mv`/`tee`/`chmod`/`chown` 等）；任何管道进 shell 的内容（`curl … | sh`、`echo … | base64 -d | sh`，包括经过 `env`、`command`、`exec`、`busybox`）；`sudo`/`doas`/`pkexec`/`su`；磁盘和格式化工具（`mkfs`、`fdisk`、`dd of=/dev/…`、`diskutil` 等）；电源命令（`shutdown`、`reboot` 等）；`eval`；解释器一行代码（`python -c`、`perl -e`、`node -e` 等）；命令位置上的命令替换（`$(echo rm -rf /)`）；编码过的 PowerShell。`nice`、`timeout`、`xargs` 这类启动器，只要某个后缀危险，整条就危险。原因显示在审批请求里。`--yolo` 和任务的 `--allow-all` 都不能跳过。写入路径会先沿着最近的已存在目录解析（含符号链接），再和工作目录比较。
- **其余命令**（测试、构建、普通编辑、工作目录内的 `rm`）走该模式的普通策略。解析器不信任的行（引号不配对、看不清脚本的 `bash script.sh`、`find -exec`）标签仍是空的。模型检查开启时这些行会询问，不会被低分自动放行。

`&&`、`||`、`|`、`;` 按段分类，括号里的子 shell 会整段保留，所以 `(echo | sh)` 仍是一条命令。管道进 shell 算危险，即使每一段单独看都普通。下载内容管道进 shell 仍用更具体的原因，中间夹了别的命令也一样（`curl … | cat | sh`）。`$(...)` 和反引号会按引号和转义再分类，所以 `echo "$(printf ')'; rm -rf /)"` 是危险的，而单引号里的 `'$(rm -rf /)'` 不会执行。`bash -c` 会把脚本文本重新送进分类器；脚本整体只读时仍算只读。`eval` 一律危险，除非重新分类已经给出更具体的危险原因。

### 可选的 Jev 风险检查

设置了 `TYPESAFE_API_KEY` 时，名单没有直接决定的 `bash` 命令会再过一层模型。密钥只从该环境变量读取，不进配置文件，也不进审批文案或日志。没有密钥时不会调用模型，名单没有决定的命令仍走上面的审批模式。名单本身不论有没有密钥都生效，而且比以前更严：任何管道进 shell、`eval`、解释器一行代码、命令位置上的命令替换，以及后缀危险的启动器，都会被标成危险。

`noul < runBelow`（默认 0.3）直接运行；`noul > askAbove`（默认 0.7）询问；闭区间（含两个边界）走现有审批模式。超时（默认 2 秒，`bashRisk.timeoutMs`）、HTTP 错误、坏响应、重定向或调用时没有密钥，都改为询问，不会放行。`--yolo` 仍会跳过中间分数和普通命令的提示，但跳不过名单命中、高于 `askAbove` 的分数，以及失败的检查。`--sandbox` 只影响已经允许执行的进程如何被装进沙箱，既不跳过检查，也不会被“可以运行”关掉。

阈值写在 `~/.gg/config.json` 的 `bashRisk` 里（`runBelow`、`askAbove`、`timeoutMs`）。端点默认 `https://api.typesafe.ai/v1/systemone`，可用 `TYPESAFE_API_URL` 或 `bashRisk.endpoint` 覆盖，URL 里不能带用户名或密码。

### 沙箱

`--sandbox` 默认关闭。打开后，`bash` 会尝试放进操作系统提供的 helper：

- Linux：`bwrap`。文件系统只读，工作目录可写，`/tmp` 是新的 tmpfs，并带 `--die-with-parent`。tmpfs 挂在绑定工作目录之前，所以位于 `/tmp` 下的工作区仍然可见。
- macOS：`sandbox-exec`。禁止写文件，但允许工作目录、`/tmp` 和用户临时目录。
- 其他平台，或 helper 不在 `PATH` 里、或起不来（用户命名空间关闭、seatbelt 被拒）：命令照常执行，输出里会说明沙箱不可用。

探测每个进程只做一次。沙箱里的命令用 `shell -c`，避免登录 profile 往工作目录外写文件而导致沙箱失败。网络不隔离。

### 已知限制

- 分类器不是 shell。别名、`PATH` 里更靠前的同名二进制，以及“这一条写出脚本、下一条再执行”仍然可能漏过名单。解释器一行代码、`eval`、管道进 shell、命令位置上的替换已经算危险。剩下的在模型检查开启时失败关闭：名单不信任的行会询问，而不是靠低分自动运行。模型不能代替名单。
- 只有 `~` 和 `$HOME` / `${HOME}` 被当成家目录。`rm -rf $DIR` 不会被当成灾难性删除。
- 只读名单按程序名匹配。`PATH` 里更靠前的同名二进制也会被信任。启用并且真正生效的沙箱不依赖这个名字。
- `--yolo` 和 `--approval never` 会以用户身份运行普通写入，以及分类器没有标成危险的任何 shell 命令。
- 沙箱不拦截网络。macOS 上 `/tmp` 和用户临时目录仍可写。helper 探测失败时降级为无沙箱，而不是拒绝命令。
- Windows 没有沙箱 helper。
- Windows 在 CI 里会编译，但守护进程的 pidfile 锁在该平台上不可用；`ggd` 会以明确的错误拒绝启动，而不是在没有单实例保护的情况下静默运行。
- 非 Unix 平台上 `processAlive` 始终认为持有者仍然存活，因此只要过期的会话锁里记录了 PID 就不会被回收：`gg` 崩溃后会留下 `session.jsonl.lock`，之后打开会话都会因锁定而失败，直到手动删除该文件。锁文件损坏、读不出 PID 时仍会按过期锁回收。
- 在提示里批准、传入 `--yolo`，或给任务加 `--allow-all`，工具都以用户自己的权限运行。审批是检查点，不是隔离边界；可选沙箱只额外限制文件系统写入。

## 质量门禁

每个 PR 都要带着绿色 CI 来、保持可 review：

- **CI**：6 个 check（ubuntu-latest 和 macos-latest 的 Go、Web、Electron）必须过；`go vet ./...` 在 CI 跑，必须干净。
- **Race**：`internal/...` 全部跑 `go test -race`（CI 在 Linux 跑）。
- **格式**：`gofmt -l` 干净。push 前本地跑 `make check`——它跑格式、vet 和全量测试。
- **新包**：接口先行、核心路径单测、类型化错误、导出符号写 doc 注释。
- **大小**：PR 控制在 ~500 行以内，一个 reviewer 能装进脑子；大的拆成 stacked phases。
- **Review**：Codex review 意见独立核实——先对照代码确认再修，不唯 review 是从。有效的 P0/P1/P2 修掉；P3 看判断。CI 全绿才合。
- **平台**：正式支持 Linux 和 macOS。`internal/tools` 和 `internal/app` 还必须能为 Windows 编译（`GOOS=windows go build`），每个平台拆分的新文件都要配 `other` stub，保证任意 Unix 目标都能编译。
