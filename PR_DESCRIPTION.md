# feat(flow): harden worker handoffs and streamline scheduling

## Summary

现有 Cove Flow 按批次等待 Worker 完成并集成，短依赖链会被无关任务拖住。此次变更加固 Phase 1 的完成协议和异步求助，加入可选的节点级增量集成和任务级自检，并在 DAG 中提前展示文件重叠。

建议以 Draft 供评审。增量范围以 `0a0eebc..b249d43` 为准，覆盖路线图与本轮已集成的实现。本地功能分支当前停在 `0a0eebc`，该基线已统一 Tester 和 Reviewer 的质量裁决并将返修派给任务 owner。当前本地远端跟踪引用 `origin/feat/multi-agent-orchestration` 停在更早的 `55b42b3`，若以该引用为 PR 基线，差异也会包含这笔质量裁决变更。

## 实现与契约

| 变更 | 行为与主要文件 |
| --- | --- |
| Worker 完成协议 | `finish_task(summary, changed_files, verification_notes)` 仅在 Worker 作用域暴露，结构化结果随步骤保存。成功的 turn 优先采用工具结果。文本兜底要求简报和末尾三行内的独立 `COVE_TASK_DONE`，容忍文末空行、Markdown 包裹及指定的中英文句号和感叹号。阻塞、失败、取消或中断优先于完成回执，其他阶段沿用各自判定。涉及 `internal/agent/flow_tools.go`、`internal/ui/flow_queue.go`、`flow_collaboration.go`。 |
| 自治与调度 | `Flow.Autonomy` 支持 `strict` 和显式启用的 `auto_integrate`。前者保留逐批人工集成。后者可把已完成且已提交的干净 Worker 分支单独合入 lead，写入 `Integrated` 后重算就绪节点，下游从更新后的 lead HEAD 创建 worktree。带未提交改动的任务走批次集成。工作树创建和 lead 写入串行化，任务顺序与已准备前缀仍用于定位 worktree。涉及 `internal/ui/flow_queue.go`、`flow_integration.go`、`flow_conflict.go`、`internal/git/integration.go`。 |
| 异步求助 | `request_help` 挂起请求方，无关 Worker 可以继续派发和执行。自动档可回填判定为纯指导的回复。任务图变更及无法判定为纯指导的回复保留确认门禁。涉及 `internal/ui/flow_collaboration.go`、`flow_dispatch.go`。 |
| 任务自检与全局检查 | `FlowTask.CheckCommand` 在 Worker worktree 中执行。失败时由原 Worker 在原 worktree 自修一次，复检失败则暂停。非空 `Flow.CheckCommands` 覆盖旧单条 `CheckCommand`，按序执行，首个失败即短路，输出写入 `verifyErrors`。复用带引号的参数拆分、无 shell 执行、全局检查链共享的 15 分钟超时及每条命令最近 4096 字节的输出。涉及 `internal/config/flow.go`、`internal/ui/flow_check.go`、`flow_queue.go`。 |
| 结构化交接 | `AgentRole` 新增 `Effort` 和可选 `Skills`，角色快照复制切片。`FlowTask` 新增 `ScopePaths` 和持久化的 `DiffStat`。下游提示词附上可用的 Git 变更统计、文件清单和结构化完成报告，按 rune 分配报告预算，保留报告尾部结论与完整 scope 块。涉及 `internal/config/flow.go`、`internal/ui/flow_persist.go`、`flow_prompt.go`、`flow_integration.go`。 |
| DAG 重叠预警 | 顶部文件提示和节点徽标复用现有 worktree 重叠状态，可点击定位到 Changes 中的文件。八种 locale 同步更新。涉及 `internal/ui/flow_graph.go`、`internal/i18n/locales/`。路线图见 `docs/zh-CN/orchestration-roadmap.md`。 |

## 人类门禁与范围

协调者继续只读。完成回执和质量裁决传递状态，执行授权仍由现有门禁核发。合并冲突停在 `conflict`，沿用预览、AI 解决和人工确认。预算触顶、验收失败及需批准的修复检查点保留各自的暂停或确认路径。回滚、最终交付、远端推送和 PR 合并保留人工确认。

本轮维持 Pure Go、原生 UI 和本地优先架构。Git、检查与 Agent 工作在后台运行。Compare、轻量单次委派、自定义模板、多 Reviewer、看门狗和跨 CLI 桥接留在后续路线图。

## 风险、兼容与回滚

- **高风险，合并前需返修。** 自动集成后的下游 worktree 可能执行上游改过的 setup 脚本，且 setup 默认启用。应在自动派发时禁用未经信任的脚本，改动后的脚本应重新确认。涉及 `internal/ui/flow_queue.go`、`internal/git/git.go`、`internal/config/prefs.go`。
- **高风险，合并前需返修。** `ScopePaths` 当前是提示词约束，批次和增量集成缺少实际路径授权校验。应根据 Git 变更清单在集成前拦截越界修改。涉及 `internal/ui/flow_prompt.go`、`flow_integration.go`、`internal/git/integration.go`。
- **中风险。** 自动回填指导复用自治档位，纯指导判定依赖文本启发式。MCP 路径凭据也可能被同权限本地进程从启动参数读取。
- 所列新增持久化字段使用 `omitempty`。旧存档缺少自治档位或值不受识别时按 `strict` 读取，旧单命令配置继续有效。缺少 Worker 基线的历史任务继续使用可用的旧报告。
- 运行时回退可将后续 Flow 的自治档位设为 `strict`，关闭自动集成及指导自动回填。这个设置只影响后续调度。已产生的本地集成提交应通过现有人工回滚流程处理。回退版本前应保留现有存档，照顾旧版本重存时可能丢失新字段的情况。

## Verification

复核基线为 `b249d43`，平台为 macOS arm64，Go 1.27.3。

- `CGO_ENABLED=0 go build ./...` 和 `CGO_ENABLED=0 go vet ./...` 均通过。
- 编排专项测试复跑通过，覆盖 `internal/ui`、`internal/agent`、`internal/config` 和 `internal/i18n`。
- `CGO_ENABLED=0 go test -v ./...` 全仓通过。首次运行受沙箱回环端口限制，允许本地监听后复测通过。

- 合成 Git 和本地测试覆盖 A 完成即唤醒 C、B 仍运行、lead HEAD 推进、C 的基线和提示词、冲突暂停与恢复，以及下游创建 worktree 期间的并发完成。
- 检查链覆盖多步顺序、失败短路、旧存档单命令、原 worktree 自修和复检失败。协议和调度用例覆盖完成回执正反例、DAG 上限和成环、异步求助、严格和自动自治、角色快照和提示词预算。
- Headless `ui.NewTester` 覆盖 Light/EN 与 Dark/zh-Hans 的有无重叠、长路径和溢出计数、双 split pane 的唯一 key、点击定位，以及八语言 key 和占位符一致性检查。Light/Dark 截图由 task8 验证，本轮未重新生成截图。
