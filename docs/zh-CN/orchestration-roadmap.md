# Cove 多 Agent 编排竞品对比与优化路线图

> **评估范围**：当前工作树（`feat/multi-agent-orchestration`）桌面端多 Agent 编排功能（Flow、Team Chat、Role Library、DAG 调度、集成验证与交付闭环）
> **对标产品**：Orca（`stablyai/orca`）、T3 Code（`pingdotgg/t3code`）、Multica（`multica-ai/multica`）
> **最后更新**：2026-12-13

---

## 1. 现状盘点：Cove 编排已具备的核心优势

在讨论差距前，先明确当前分支已经建立起、后续迭代**必须保留**的工程护城河：

1. **严格的只读 Coordinator 与人类门禁**
   - Coordinator 被限制在只读规划模式（`internal/agent/permissions.go` 的 `CoordinatorMode`），无法直接改代码或绕过人工直接派发执行。
   - 协作工具通过按单次 Turn 签发的一次性本地 HTTP MCP 服务暴露（`internal/agent/flow_tools.go`），范围严格绑定到当前步骤（`split` / `assist` / `worker`），安全边界清晰。
2. **完整的 Git Worktree 工程交付闭环**
   - 覆盖 `规划/拆解 → 并发 Worktree 执行 → 批次集成与冲突预览/AI 解决 → 本地 Check + Tester + Reviewer + 自动修复 → PR / CI / Fast-Forward 交付 → 批量清理工作树与本地分支`。
3. **务实的并发与成本护栏**
   - 支持单 Flow 与全局并发槽位上限（`flow_queue.go`）、Token 预算门禁、单次跨 Provider Quota Fallback、隐藏内部工作树、异常恢复以及支持缩放平移的 DAG 图（`flow_graph.go`）。

---

## 2. 多 Agent 编排能力矩阵对比

| 编排维度 | Cove（当前分支） | Orca | T3 Code | Multica |
| :--- | :--- | :--- | :--- | :--- |
| **任务拆解与 DAG 调度** | ✅ 1–12 任务 DAG，按批次屏障推进 | ✅ Task DAG + Worker 派发 | ⚠️ 以单线程/轻量委派为主 | ✅ Issue 依赖图 + 自动唤醒 |
| **下游解锁粒度** | ⚠️ 整批完成且人工确认集成后解锁 | ✅ 单 Worker 完成后可由监督者立即推进 | — | ✅ 阻塞 Issue 解决即自动唤醒下游 |
| **自治 / 人工门禁策略** | ⚠️ 每批集成强制停顿确认 | ✅ 可配置 Decision Gates | ✅ 轻量交互确认 | ✅ 仅合并/发布设 Review Gate |
| **Worker 求助与监督** | ⚠️ `request_help` 等全批结束后再 `assist` | ✅ 异步 `ask/reply` 监督回路 | ⚠️ 同线程切换人工介入 | ✅ Issue 评论流实时协作 |
| **同题赛马（Best-of-N）** | ❌ 仅支持 Map-Merge 拆解合并 | ✅ Fan-out 同题多 Agent 对比择优 | ⚠️ 偏向同线程切模型接力 | ❌ 偏向分工协作 |
| **轻量单次子委派** | ❌ 需走完整 Team/Flow 流程 | ✅ 随时拉起一次性 Worker 并取回结果 | ✅ 同线程跨 Agent 委派子任务 | ✅ Squad Leader 动态路由 |
| **Worker 完成判定** | ⚠️ 依赖文本末尾精确输出 `COVE_TASK_DONE` | ✅ 显式 `worker_done` 工具/CLI 信号 | — | ✅ 结构化状态流转 |
| **跨 CLI 协作工具覆盖** | ⚠️ 仅 Claude / Codex / HTTP-MCP ACP | ✅ 统一 `orca` CLI，全 Agent 通用 | ⚠️ 依赖适配层 | ✅ 统一 `multica-cli`，30+ CLI 通用 |
| **验证与 Review 机制** | ⚠️ 全局单条 `CheckCommand` + 单一 Reviewer | ⚠️ 灵活命令与 Review 批注 | ⚠️ 人工 Diff Review 为主 | ✅ 多阶段工作流交接与 Review Gate |
| **角色能力与边界约束** | ⚠️ Provider / Model / Prompt | ✅ 独立 Worktree + Prompt 约束 | ⚠️ 模型/工具级配置 | ✅ Reusable Skills + 专职角色 |
| **并发冲突预警** | ⚠️ 集成时冲突预览与 AI 解决（未接入实时重叠） | ⚠️ Worktree 隔离 + 事后合并 | ⚠️ Worktree 隔离 | ⚠️ PR 阶段检测 |
| **模板与知识沉淀** | ⚠️ 仅 2 个内置模板，可复用单次历史 Run | ⚠️ Skill/Workflow 脚本化 | ⚠️ 自定义动作与 Prompt Link | ✅ 可复用 Skills + `pgvector` 持久化知识 |

---

## 3. 核心不足与代码级诊断

### 3.1 调度模型为“整批屏障 + 强制人工停顿”，长链路 DAG 吞吐率低

- **代码现状**：
  - `internal/ui/flow_tasks.go`（`readyWorkers`）要求任务的所有依赖必须满足 `Integrated == true` 才会进入就绪集合。
  - `internal/ui/flow_queue.go`（`batchComplete`）和 `internal/ui/flow_integration.go`（`integrateBatch`）要求**当前波次所有就绪任务全部完成**，然后流程停留在 `state = "integrate"` 等待人工确认集成，合入后才解锁下一波。
  - `scheduleBatch` 调用 `leadTree.CleanHead(ctx)` 取得 lead checkout 的 `HEAD`，再以该提交为起点创建下游 worktree（`internal/ui/flow_queue.go:275-277`）。若只放宽 `readyWorkers` 的判定，C 的基线就可能缺少 A 的改动。
- **核心痛点**：
  - **短板效应严重**：A 与 B 并行，A 2 分钟完成且下游 C 仅依赖 A，但只要 B 跑 15 分钟，C 就必须干等 B 结束并等待人工点击集成。
  - **人工打断频繁**：多波次复杂任务每波都要人工点“集成”，无法真正实现“确认计划后放手跑完，只在异常或验收时介入”。
- **优化方案**：
  1. **引入编排自治模式（Autonomy Level）**：在 `config.Flow` 新增字段（如 `Autonomy: "strict" | "auto_integrate"`）：
     - `strict`（保留默认）：每波集成前人工确认；
     - `auto_integrate`：无冲突且满足验证条件时自动提交并合入集成树，仅在**合并冲突、检查失败、预算触顶、Coordinator 改图或最终验收**时停下来通知用户。
  2. **升级为节点级增量集成（Incremental Integration）**：A 完成后，必须先将其改动干净合入 lead checkout，确认更新后的 `HEAD` 包含 A 的改动，再标记 `Integrated = true` 并重新计算 `readyWorkers`，解锁只依赖 A 的 C。遇到脏工作区或合并冲突时，暂停集成并等待人工处理，期间保持下游锁定。

---

### 3.2 Worker 求助（`request_help`）阻塞整波调度，缺少异步单点监督

- **代码现状**：
  - `internal/ui/flow_queue.go`（`scheduleBatch`）检测到 `pendingHelp(f)` 为真时，立即停止派发排队中的其他任务，且必须等当前所有正在运行的兄弟 Worker 全部结束，才进入 `assist` 阶段让 Coordinator 统一答复。
  - `internal/ui/flow_collaboration.go`（`finishAssistance` / `resolveAssistance`）在 Coordinator 答复后强制进入 `paused`，需人工点击应用建议后才恢复。
- **核心痛点**：
  - 单个 Worker 卡在一个局部问题（如接口字段命名或边界行为），既拿不到及时回复，又会把整条流水线的新任务派发堵死。
- **优化方案**：
  - 将 `assist` 解耦为**单 Worker 异步求助通道**：仅挂起调用 `request_help` 的该 Worker，不阻止其他无关兄弟任务的派发与执行。
  - 立即在后台触发 Coordinator 针对该 Worker 的只读答复：
    - 若 Coordinator **仅返回文字指导（Guidance）** 且用户启用了自动监督，直接回填 `step.Guidance` 并恢复该 Worker；
    - 若 Coordinator 调用 `revise_plan` 变更任务图或依赖，则进入人工确认门禁。

---

### 3.3 编排范式单一，缺少“同题赛马（Compare / Best-of-N）”与“轻量单次委派”

- **代码现状**：
  - 当前 Flow 状态机围绕单一模式构建：**拆解多个子任务 → 并行实现不同部分 → 全部合入同一集成树**。
  - 缺少对“同一任务由多个模型/角色独立实现并择优”以及“普通对话内临时委派子任务”的原生支持。
- **核心痛点**：
  - 面对高不确定性的架构实现或疑难 Bug，开发者常希望让 Claude、Codex、Antigravity **同题并行各做一版**，跑完同一套单测后横向比 Diff 挑最好的一版合并（Orca 的高频核心用法）。
  - 日常单 Agent 对话中只想让另一个 Agent 帮忙做一次 Code Review 或写一段基准测试，走完整 Team + Plan + Integrate 流程过重。
- **优化方案**：
  1. **新增 Compare（Best-of-N）编排模式**：
     - 复用现有的多 Worktree 并发派发、统一 `CheckCommand` 跑分与结果 Diff 对比能力；
     - 收尾阶段不执行多分支 Merge，而是展示各候选者的测试结果、改动行数、耗时/Token 与 Diff 切换器，提供 **“采纳此方案（Fast-Forward / Create PR）并清理其余候选 Worktree”** 一键动作。
  2. **轻量单次委派入口**：在单 Agent 对话的动作栏/斜杠命令提供“委派评审 / 委派验证”，在只读或临时 worktree 中起单次子会话并把结构化结论回传原线程。

---

### 3.4 Worker 协作协议覆盖不均，且任务完成判定偏脆弱

- **代码现状**：
  - `internal/agent/flow_tools.go` 仅向 Claude（`--mcp-config`）、Codex app-server（`-c mcp_servers.cove_flow.url=...`）及声明支持 HTTP MCP 的 ACP Agent 注入协作工具；其余 CLI 在编排中无法使用 `report_progress` / `request_help` / `dispatch_tasks`。
  - `internal/ui/flow_queue.go`（`checkFlowCompletion`）强依赖模型回复最后一行精确输出 `COVE_TASK_DONE`，否则直接标记 `TurnInterrupted`（`flow.unconfirmed`）。
- **核心痛点**：
  - 不同 CLI 在编排中的体验断层明显；
  - 某些模型即使完整完成了编码任务，仅因末尾多写了一句礼貌性收尾或标点符号就会被误判为未确认完成，触发无谓重试。
- **优化方案**：
  1. **新增显式结构化工具 `finish_task`**：在 `flowToolList("worker")` 中增加 `finish_task(summary, changed_files, verification_notes)` 作为主完成信号（对标 Orca 的 `worker_done`）。
     - 在 `internal/agent/flow_tools.go` 同步修改 `flowToolAllowed`（第 17 行，仅向 Worker 开放）、`flowToolList`（第 31 行，声明三个字段）和 `validFlowArguments`（第 156–168 行，按工具校验参数）。当前 Worker 调用必须恰好提供一个 `message` 字段，第 162 行的字段数检查会拒绝三字段请求。
     - 同步修改 `checkFlowCompletion`（`internal/ui/flow_queue.go:349-366`），优先认可本轮有效的结构化完成信号，缺失时再检查文本标记。否则即使工具调用成功，文本兜底仍会因缺少尾行标记而将任务判为未确认。
  2. **放宽无工具 CLI 的兜底判定**：对不支持工具注入的 CLI，保留 `COVE_TASK_DONE` 兜底，但放宽匹配规则（允许末尾存在空行/轻微标点，或检查最后 N 行独立行出现该标记）。
  3. **扩大协议适配覆盖面**：为不支持 HTTP MCP 的 CLI 提供轻量 stdio MCP 代理或本地 CLI 回调桥接，逐步拉齐 16+ Provider 的编排一等公民体验。

---

### 3.5 验证体系偏粗、Review 单一、工作流模板不可自定义沉淀

- **代码现状**：
  - `internal/config/flow.go` 中整条 Flow 只有一个全局 `CheckCommand`，仅在最后一批全部集成后由 `internal/ui/flow_check.go` 执行一次。`splitCheckArgs` 支持单、双引号与反斜杠转义，命令不经 shell 执行，因此不支持管道与重定向（`internal/agent/check.go:28-84`）。
  - Review 阶段固定为单一 Reviewer 角色。
  - `internal/ui/flow_editor.go`（`renderFlowTemplates`）仅有 `parallel` 和 `sequence` 两个内置模板，用户无法保存自己的自定义工作流模板（只能复用某次历史 Flow）。
- **核心痛点**：
  - 前端任务和后端任务的验证命令往往不同（如 `pnpm typecheck` vs `go test ./internal/...`），等全部合入集成树才发现某个 Worker 编译失败，排障与返工成本高。
  - 无法并行做多维度审查（例如“安全 Reviewer + 架构/性能 Reviewer”）。
- **优化方案**：
  1. **支持 Per-task 自检命令 + 多条全局检查链**：允许为单个 `FlowTask` 配置可选 `CheckCommand`（Worker 完成后先在自己的 Worktree 内运行自检，失败可直接在本 Worktree 触发自修，避免污染集成树）；全局验证支持配置多步检查列表（如 `lint` → `test` → `build`）。
  2. **支持多 Reviewer 并发审查**：允许在收尾阶段配置多个并行 Reviewer 角色，汇总各自 findings 到统一的修订面板。
  3. **自定义 Workflow Templates 持久化**：将“角色组合 + 默认任务拓扑 + 检查项 + 自治档位 + 预算策略”保存为可复用模板，而不仅限于保存 `SavedTeam`。

---

### 3.6 角色约束与上下游交接偏薄，尚未联动实时文件重叠预警

- **代码现状**：
  - `internal/config/flow.go` 中的 `AgentRole` 仅包含 `ID / Name / Provider / Model / Prompt`，无法配置 `Effort`（推理强度）、允许修改的目录边界（`ScopePaths`）或关联的本地 Skills。
  - `internal/ui/flow_prompt.go`（`flowPrompt`）向上游传递上下文时，主要拼接上游最后一条自然语言消息并做头尾截断（`formatDepReport`），缺少结构化代码变更事实。
  - Cove 已有跨 Worktree 文件重叠检测模块（`internal/ui/overlap.go`、`internal/git/overlap.go`），但尚未接入编排 DAG 视图与调度过程。
- **核心痛点**：
  - 并行 Worker 容易越界修改共享文件，等到集成阶段才爆发合并冲突；
  - 上游长回复被截断后，下游经常丢失具体新增文件路径或关键签名信息。
- **优化方案**：
  1. **丰富 `AgentRole` 与 `FlowTask` 契约**：
     - `AgentRole` 新增 `Effort` 与可选绑定 `Skills`；
     - `FlowTask` 新增 `ScopePaths []string`（由 Coordinator 拆图时声明建议修改范围，并在 Worker Prompt 中明确边界约束）。
  2. **将 `overlap.go` 实时接入 DAG 节点**：当同一波次的两个并行 Worker 修改了同一文件，实时在对应 DAG 节点与顶部提示栏高亮冲突预警，方便用户在合并前介入或暂停其一。
  3. **结构化上下游交接产物**：在 `flowPrompt` 注入上游依赖报告时，自动附带上游 Worktree 的 `git diff --stat` 与新增/修改文件列表（若采用 `finish_task`，一并附带其结构化 `summary` 与 `verification_notes`），降低纯文本截断的信息损失。

---

### 3.7 节点级可观测性与异常看门狗仍可细化

- **代码现状**：
  - 目前具备整条 Flow 维度的 `TokenBudget` 和最近 300 条 Activity 事件日志，但缺少**单 Worker 超时 / 长时间无输出看门狗**。
  - `internal/ui/flow_graph.go` 的节点卡片主要展示状态与角色信息，未直接呈现单节点的耗时、Token 消耗与代码变更统计。
- **核心痛点**：
  - 某个 CLI 子进程卡死或陷入死循环时，会长期占用并发槽位并拖垮整条 Flow；
  - 复杂 DAG 跑完或进行中时，很难一眼判断哪个任务最耗时、哪个任务最烧 Token。
- **优化方案**：
  1. **单任务看门狗（Watchdog）**：支持为 Worker 配置可选单任务超时/无事件空闲超时，触发后自动暂停该节点、保留工作区并推送提醒到 Inbox，同时释放全局并发槽位给其他任务。
  2. **DAG 节点指标强化**：在 `flow_graph.go` 节点卡片上直接展示 `耗时 · Token/费用 · +add/-del · 文件重叠徽标`，并在 Flow Results 汇总各角色/节点的耗时与成本分布。

---

## 4. 建议落地路线图

按**投入产出比**与**风险可控性**分为三个阶段推进：

### Phase 1：协议加固与调度提效（高优先，直接解决核心卡点）
- [ ] **Worker 显式 `finish_task` 工具**：在 `internal/agent/flow_tools.go` 新增工具，`flow_queue.go` 优先认结构化完成信号并放宽 `COVE_TASK_DONE` 兜底容错。
- [ ] **编排自治档位（`strict` / `auto_integrate`）**：无冲突时支持自动集成并推进，保留冲突/失败/验收门禁。
- [ ] **单 Worker 异步求助**：`request_help` 不再卡住整波新任务派发和兄弟任务执行。
- [ ] **DAG 实时文件重叠预警**：将 `internal/git/overlap.go` 接入正在执行的 Flow 并行节点并在 `flow_graph.go` 高亮展示。

### Phase 2：补齐核心缺失范式与验证粒度（拉开体验差距）
- [ ] **Compare（Best-of-N 同题赛马）模式**：多模型同题并发执行 + 统一 `CheckCommand` 对比 + Diff 横向审查 + 择一采纳与一键清理。
- [ ] **节点级增量集成**：`scheduleBatch` 从 lead checkout 的 `HEAD` 创建下游 worktree（`internal/ui/flow_queue.go:275-277`）。单任务必须先干净合入 lead checkout，才能解锁依赖已全部集成的下游任务。遇到脏工作区或合并冲突时暂停，待人工处理后再继续。
- [ ] **Per-task 自检命令 & 多步检查链**：Worker 合并前自检，减少集成树返工。
- [ ] **角色与交接增强**：`AgentRole` 增加 `Effort`、`FlowTask` 增加 `ScopePaths`，上游交接自动注入结构化 `git diff --stat`。

### Phase 3：可观测性、模板沉淀与生态拉齐（打磨成熟度）
- [ ] **DAG 节点级指标与看门狗**：节点展示耗时/Token/变更行数，增加单任务超时自动暂停与释放槽位。
- [ ] **自定义 Workflow Templates & 多 Reviewer 并行**：支持完整编排配置沉淀为模板，收尾支持多视角并行审查。
- [ ] **轻量单次委派 & 跨 CLI 协作工具拉齐**：普通会话一键发起单次只读评审/验证子任务，为非 HTTP-MCP CLI 补齐桥接方案。

---

## 5. 架构边界与不做清单（Non-Goals）

为保持 Cove 轻量化原生桌面和工程可靠性的核心优势，后续编排优化应明确避开以下反模式：

1. **不破坏只读 Coordinator 安全边界**：无论自治档位如何提升，Coordinator 始终只负责规划、答疑与提案，不直接修改用户代码或未经确认直接 push/merge 到远端主分支。
2. **不隐藏冲突与破坏性 Git 操作**：`auto_integrate` 仅适用于干净无冲突合入；任何合并冲突、回滚、远端推送和 PR 合并必须保留明确的人类确认门禁。
3. **不引入重型外部基础设施**：不为了对标 Multica 引入 PostgreSQL / Redis / 外部消息队列等重依赖，坚持 Pure Go（`CGO_ENABLED=0`）与本地优先存储架构。
