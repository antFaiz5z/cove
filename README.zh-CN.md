<div align="center">
  <img src="assets/logo.svg" alt="Cove Logo" width="88" height="88" />
  <h1>Cove</h1>
  <p><strong>轻量级纯 Go 原生桌面工作区，在隔离的 Git Worktree 中并行运行与审查多个 AI 编程 Agent。</strong></p>

  <p>
    <a href="README.md">English</a> · <strong>简体中文</strong>
  </p>

  <p>
    <a href="https://github.com/murongg/cove/releases/latest"><img src="https://img.shields.io/github/v/release/murongg/cove?sort=semver&label=Release" alt="Latest Release" /></a>
    <img src="https://img.shields.io/badge/Go-Pure%20Go%20%7C%20CGO__ENABLED%3D0-00ADD8?logo=go&logoColor=white" alt="Pure Go Zero CGO" />
    <a href="https://github.com/murongg/cove/releases/latest"><img src="https://img.shields.io/badge/Desktop-macOS%20%7C%20Linux%20%7C%20Windows-11131A" alt="Desktop Platforms" /></a>
    <a href="https://testflight.apple.com/join/egc2MqMT"><img src="https://img.shields.io/badge/iOS-TestFlight-0A84FF?logo=apple&logoColor=white" alt="iOS TestFlight" /></a>
    <a href="https://github.com/murongg/cove/releases?q=%22Cove+Mobile+android%22"><img src="https://img.shields.io/badge/Android-APK-3DDC84?logo=android&logoColor=white" alt="Android APK" /></a>
  </p>

  <br />

  <img src="assets/banner.png" alt="Cove 桌面端与移动端协同工作区" width="100%" />
</div>

---

## 简介

Cove 是基于 [MyGo](https://github.com/egoist/mygo) 构建的 GPU 渲染原生桌面工作区——**零 WebView**、**零 Electron**、全程 **`CGO_ENABLED=0`**。

无需在无数终端标签页之间来回切换，也不必担心多任务修改冲突。Cove 为每个任务自动隔离独立的 **Git Worktree**，在同一界面内实时流式展示 Agent 思考过程、工具调用与审批卡片，内置 Diff 审查与嵌入式终端，并支持通过局域网或 Tailscale 实时同步到原生 **iOS / Android** 手机端。

## 核心特性

- **并行 Git Worktree 隔离** — 为每个任务创建独立的 Git worktree 与分支，无需 `git stash`。可在工作区内直接查看变更、提交、推送并创建 Pull Request（基于系统 `git` 与 `gh` CLI）。
- **GitHub PR 与 CI** — 登录 `gh` 后，Cove 按 Worktree 当前分支自动查找 GitHub.com 上的开放 PR，包括在外部创建的 PR。点击编号打开 GitHub，点击状态图标查看检查、失败日志和审查意见，也可让 Agent 修复、确认重跑或在合并后清理 Worktree。识别到推送或创建 PR 后，CI 结果和提交短 SHA 会显示在发起操作的会话中。已关联的旧提交最多继续跟踪 24 小时。
- **支持本地 CLI 编程 Agent** — 自动探测 `PATH` 中已安装的 CLI，提供流式输出、会话恢复、模型与思考深度切换、图片/文件附件、内联权限审批卡片，以及内置 CLI 版本更新检查。
- **会话标题** — Cove 先显示首条消息，收到本地 Agent 返回的标题后自动更新，无需额外调用模型。按 `Cmd/Ctrl+R` 可同时修改标签页和侧边栏中的会话名，清空名称即可恢复自动标题。
- **多标签页与分屏工作流** — 支持多标签管理（固定、颜色标记、重命名、拖拽排序）、左右分屏并行对话（`Cmd/Ctrl+\`）以及全局 `Cmd/Ctrl+K` 命令面板。
- **内置 Diff 审查与嵌入式终端** — 右侧可折叠的 Unified / Split 视图变更面板（`Cmd/Ctrl+D`），配合按 Worktree 隔离的上滑式原生 `libghostty-vt` 终端托盘（`Ctrl+\``）。
- **原生移动端协同与无界面守护进程** — 支持二维码一键配对原生 **iOS**（SwiftUI，iOS 18+，支持实时活动 Live Activity 与 Face ID）和 **Android**（Kotlin Jetpack Compose，Android 8.0+）客户端；支持局域网、[Tailscale](docs/zh-CN/tailscale-setup.md) 或[自建中转服务器](docs/zh-CN/relay-setup.md)（`cove-serve relay`，手机免 VPN 直连）跨网访问，并可通过 `cove serve` 在常驻主机上无界面运行。
- **原生体验与 8 国语言支持** — OKLCH 浅色/深色主题、自定义界面与等宽字体及缩放、SHA-256 校验的应用内自动更新，并内置 **English**、**简体中文**、**繁體中文**、**日本語**、**한국어**、**Español**、**Français**、**Deutsch** 八种语言。

## 桌面端多 Agent 编排

**新建协作会话**　新建时选择「单 Agent」「多 Agent 协作」或「自定义团队」。首次确认创建后，模式固定。已有单 Agent 会话不会因输入多个 `@` 自动切换。在协作模式输入 `@` 可筛选并选择 Agent 或已保存的角色。进入「自定义团队 → 角色库」可搜索、新建、编辑、删除角色并添加执行成员。移出成员不会删除角色。点击「查看分工」确认仓库、基准分支和成员，再选择「先规划」或「派发任务」。在当前会话的任务卡里确认计划、整合及验收。

**基础流程**　从已有 Worktree 新建协作时，默认使用它的本地分支。先用「先规划」检查任务和负责人，确认后各成员在独立 Worktree 执行。协作会话的任务只能分配给确认过的执行成员。可以用 `@Codex 负责前端，@Claude 审查前端实现` 指定分工，也可以用 `@测试工程师 负责测试` 指定已保存的测试角色。团队会话需要在桌面端确认分工，手机端不能直接派发。

**继续开发**　在同一协作会话、仓库和分支上，下一轮会带入最近一轮未归档任务的目标、状态和测试、审查摘要。若上轮已验收并保留本地提交，确认页会显示提交号。新任务可从该提交继续，不会自动合并。如果目标分支已经包含该提交，就从分支最新提交开始。分支已分叉时会停止并提示。完整聊天记录、附件和未提交的修改不会带入下一轮。

在编排看板跟踪并行任务，打开收件箱集中查看待审批、需跟进、待验收的事项和未读会话。

- **编排工作区**　Cove 根据编排记录识别内部会话，默认在项目列表、已有 Worktree 选择器和命令面板中隐藏它们。磁盘目录和分支会保留。可从编排详情打开成员会话，也可在侧栏或命令面板中搜索。
- **流程图缩放**　点击图上方的 `−` 或 `+`，也可以双指捏合，或按住 `Cmd` / `Ctrl` 滚动滚轮。点击百分比恢复到 100%。

1. 在工作区添加已有提交的本地 Git 仓库，在「Agents → 我的 Agent」中启用已安装并登录的 CLI。使用额度跟踪时，可从左下角的仪表盘按钮查看和刷新。
2. 打开「编排中心 → 新建编排」，选择仓库和本地基准分支，填写目标和验收条件。也可以从当前 Git 会话的最后一条用户消息开始。四个岗位可以使用同一个 Agent，或在「Agents → 角色库」中分别保存模型与提示词。进入「Agents → 团队」可按编排查看分工、调整可编辑的分配或打开成员会话。
   - 也可以从「编排中心 → 编排模板」选择前后端并行、先后端再前端，或复用已完成的编排。复用会复制分工、依赖和验证命令，创建独立的任务和会话。
3. 可选填本地验证命令，例如 `go test ./...`。仅对可信仓库使用。Cove 会在整合目录执行这条命令，按空白分隔参数，不解释引号、管道或重定向。命令会保存在本地，避免填写密钥。
4. 选择「先规划」让协调者拆出 1–12 项任务，也可用「手动拆解」自行编写。「派发任务」沿用前后端并行模式。在「编辑计划」中可增删任务、更换角色、调整顺序或切换前置任务。保存时会检查循环依赖。确认前请检查分工。
   - 每个编排默认最多同时运行 2 个开发任务，可选 1–12。就绪任务按列表顺序占用空位。每个任务使用独立 Worktree。任务暂停后可以重新分配，整合前可以重跑。只有无下游依赖且本批还有其他任务时才可跳过。跳过不会把该目录中的改动整合进来。
   - 「全局开发并发」限制各编排同时运行的开发任务总数，默认不限。可为单个编排设置 Token 预算。达到已上报的用量上限会暂停后续自动派发，可调整上限后继续。未上报的消耗和运行中的任务可能导致实际用量超出预算。
   - 协调者会话内的「任务编排」卡片显示进度、依赖图和待处理事项。点击节点打开成员会话、工具记录和变更。可在编排详情中用 `@` 选择成员，或在协调者输入框输入 `@任务ID 消息`。忙碌时消息会排队。展开「活动记录」可查看最近 300 条事件。开发阶段暂停有计划的编排后，可在「编辑计划」中追加任务或修改后续依赖，已分配 Worktree 的任务及之前的位置会锁定。
   - 额度切换默认关闭。选定备用 Agent 后，某个步骤遇到额度或限流错误时，可由不同的备用提供方在原 Worktree 接手一次。它会收到任务上下文、角色指令及先前的部分输出。请只选择可以接收这些内容的提供方。
   - 重启会尝试重新连接已记录的后台会话。其他未完成任务会暂停。点击「继续执行」可沿用原目录、已保存的会话和进度继续工作。已完成的任务会保留，提交和合并仍需确认。
5. 检查本批修改，确认后 Cove 会提交各开发分支所有未忽略的改动，并在独立分支整合。下游任务从整合后的提交开始。冲突需在整合 Worktree 中解决并提交，然后重试。
6. 最后一批整合后，如已配置本地命令，须在 15 分钟内成功退出。随后由指定的测试角色（默认协调者）执行测试，再由审查者审查，均需明确报告通过。测试失败且责任明确时最多自动派发两轮返修。审查发现问题后，可在卡片上查看详情、选择负责人并派发修复。默认需要确认修复提交。开启「自动提交本次修复并复审」会授权 Cove 在本轮修复结束后提交整合目录中的所有未忽略变更，再执行验证、测试和审查。暂停、重启或同一目录启动其他 Agent 会使授权失效。遇到本地验证或 CI 失败，可指定任务并填写错误说明后要求返修。
   - 在「成果验收」中查看测试和审查报告，点击文件名展开基准提交至被审查提交的差异。
7. 验收后可以保留分支，或将干净的本地基准分支快进至已审查的提交。如 origin 指向 GitHub.com 且已登录 `gh`，也可核对仓库和标题，确认推送并创建 PR。「刷新 CI」手动查询状态。仅在 PR 对应已审查提交、GitHub 允许合并且检查通过后，才可确认合并。暂无检查记录时，可稍后刷新或直接在 GitHub 查看 PR。CI 返修经过复测、审查和验收后可推送到原 PR。

角色和编排记录保存在本地。协调者会收到可用角色的名称和 ID，所选 CLI 会收到目标、角色指令和相关上游输出。取消或归档会保留分支和 Worktree。在「全部状态 → 已归档」中打开记录可逐个检查并确认清理 Worktree。

## 支持的编程 Agent

Cove 直接调度你本机已安装的 Agent CLI，继续使用你自己的账号、API Key 或订阅：

| Agent | CLI 命令 | 说明 |
| :--- | :---: | :--- |
| **Claude Code** | `claude` | Anthropic Claude Code CLI，适合多文件改造与终端协作 |
| **Codex CLI** | `codex` | OpenAI Codex CLI，适合自动化编码与补丁生成 |
| **Antigravity** | `agy` | Antigravity Agentic 编程与多 Agent 编排 CLI |
| **OpenCode** | `opencode` | 开源多模型编码 CLI，支持 ACP 协议与自定义模型供应商 |
| **MiMo Code** | `mimo` | 小米编程 CLI，支持 ACP 协议。通过 `mimo auth login` 登录。 |
| **Hermes** | `hermes` | Nous Research 自主编码 Agent，支持 ACP、持久记忆与技能 |
| **ZCode** | `zcode` | 智谱 Z.ai 开源编码 Agent，支持 GLM 模型与流式协议 |
| **Pi** | `pi` | 支持本地会话和模型配置的可扩展编程助手 |
| **Grok Build** | `grok` | Grok Build 编程代理 CLI |
| **Oh My Pi** | `omp` | 可扩展编程 Agent，通过 ACP 提供模型选择和工具权限控制 |
| **CodeBuddy** | `codebuddy` | 腾讯编程 CLI，通过 ACP 提供会话恢复和工具审批 |
| **Cursor Agent** | `cursor-agent` | 旧版 Cursor CLI，通过 ACP 支持 Agent、问答和规划模式 |
| **GitHub Copilot CLI** | `copilot` | 通过 [Copilot ACP](https://docs.github.com/en/copilot/reference/copilot-cli-reference/acp-server) 使用会话命令和技能 |
| **Qwen Code** | `qwen` | 通过 ACP 使用 [Qwen Code](https://github.com/QwenLM/qwen-code) 的工作区模型和命令 |
| **Kiro** | `kiro-cli` | 通过 [Kiro ACP](https://kiro.dev/docs/cli/acp/) 恢复会话和获取命令 |
| **Cline** | `cline` | 使用 [Cline CLI](https://github.com/cline/cline/blob/main/docs/cli/cli-reference.mdx) 的本地会话、规划和执行模式 |

使用[统一版 Grok Build CLI](https://docs.grok.com/build/whats-new)（`grok` 2.x）时，请选择 **Grok Build**。如果两个命令指向同一可执行文件，Cove 会将其识别为 Grok Build。

使用独立的旧版 Cursor CLI 时，请先运行 `cursor-agent login`，再到「设置 → Agent」重新检测并选择 **Cursor Agent**。新建或恢复会话后，输入 `/` 可以查看当前会话提供的命令。Cove 会将命令和参数一起发送。未通过 ACP 提供的交互命令请在终端中使用。旧版 CLI 支持恢复会话，未通过 ACP 提供会话分叉。

使用 Copilot、Qwen Code、Kiro 或 Cline 时，请先安装并登录对应的 CLI，再到「设置 → Agent」重新检测。Cove 会在工作树中启动 `copilot --acp`、`qwen --acp`、`kiro-cli acp` 或 `cline --acp`。工具权限沿用各自的 CLI 配置。会话恢复取决于本机 CLI 的版本，Cove 暂未开放这四个 Agent 的会话分叉。

启动或恢复聊天后，输入 `/` 查看当前会话的命令。Cove 将标准 ACP 命令和参数一起发送。Kiro 的扩展命令支持单值参数，例如 `/effort high`。需要交互选择、登录、结构化参数的 Kiro 命令，以及其他仅限终端的命令，请在终端运行。Cline 使用本地会话后端。会话提供相应模式时，`/plan` 和 `/act` 会切换模式，并将命令后的文字作为提示词发送。

### 目标模式

点击附件旁的靶心图标或输入 `/goal`，输入框下方会出现「目标模式」标签，输入框内只显示目标正文。点击 × 可切回普通消息，草稿正文和已保存的目标都会保留。由 Agent 判断是否需要继续执行。

**Codex** 在输入框上方显示目标和状态。用 `/goal` 查询已保存的目标，`/goal pause` 暂停，`/goal resume` 继续，`/goal clear` 清除。需要立即中断当前轮次时，点击停止按钮。

Grok Build 和 OpenCode（2.4.6 及以上，需提供目标元数据）也能实时更新目标状态。Claude Code 通过 CLI 回执报告目标变化。模型成功结束一轮且没有待处理的后台任务时，Cove 会标为「推测已达成」。后续检查发现目标未达成时，会重新显示为进行中。展开状态栏可查看完整目标，以及 Agent 提供的 Token 用量和最近一次检查结果。重新打开会话时会恢复上次状态，「目标待继续」表示当前没有执行。

开启 Codex 额度跟踪后，点击用量受限目标旁的刷新图标，可设置额度恢复后自动继续一次。Cove 会等到轮询确认所有已报告的额度窗口都有余量，再向 Codex 核对目标。发起新一轮、替换会话或重启应用都会取消本次预约。目标预算用尽时需手动处理。

使用其他 Agent 时，点击「目标模式」标签，查看当前会话的目标操作。按 Esc 收起菜单，草稿会保留。Agent 忙碌时，目标命令会排队等待。实际可用的命令取决于 CLI 版本、配置和已安装的插件。

| Agent | 目标快捷操作 |
| --- | --- |
| Claude Code、CodeBuddy | 查询状态、清除 |
| OpenCode、Hermes、Qwen Code、DeepSeek Harness、Oh My Pi、Pi（需目标扩展） | 查询状态、暂停、继续、清除 |
| Kimi | 查询状态、暂停、继续，用 `/goal cancel` 取消 |
| Grok Build | 查询状态、暂停、继续。收到目标状态后还可在状态栏清除 |
| Kiro、MiMo Code | 清除 |
| ZCode | 继续 |
| GitHub Copilot CLI | 使用 `/goal` 或会话提供的 `/autopilot`，加 `off` 关闭 |
| Cline（需目标插件） | 用 `/goal status` 查询状态，用 `/goal off` 关闭 |
| Antigravity、Cursor Agent | 会话提供 `/goal` 时可发送目标 |
| Factory Droid | 先用 `/missions` 进入任务规划，再单独输入目标 |

对话中无法执行命令时，可选择**在 TUI 中打开**。点击终端工具栏的靶心可插入命令，检查后自行按回车提交。多行目标可复制后手动粘贴。使用插件或旧版 CLI 时，请先确认终端命令列表中有对应命令。

## 下载与安装

### 桌面端（[最新正式版](https://github.com/murongg/cove/releases/latest)）

在最新正式版页面展开 **Assets**，按系统和架构选择文件。可用同页的 `SHA256SUMS.txt` 校验下载。

| 平台 | 架构 | 文件名后缀 |
| :--- | :--- | :--- |
| **macOS** | Apple Silicon (`arm64`) | `-macos-arm64.dmg` 或 `-macos-arm64.zip` |
| **macOS** | Intel (`amd64`) | `-macos-amd64.dmg` 或 `-macos-amd64.zip` |
| **Windows** | `amd64` | `-windows-amd64-setup.exe`、`-windows-amd64.msi` 或便携版 `-windows-amd64.zip` |
| **Linux** | `amd64` | `-linux-amd64.tar.gz` |
| **Linux** | `arm64` | `-linux-arm64.tar.gz` |

### 移动端（Cove Mobile）

| 平台 | 系统要求 | 下载地址 |
| :--- | :--- | :--- |
| **iOS** | iOS 18.0+ | [**加入 TestFlight**（推荐）](https://testflight.apple.com/join/egc2MqMT) · [GitHub Releases (`.ipa`)](https://github.com/murongg/cove/releases?q=%22Cove+Mobile+ios%22) |
| **Android** | Android 8.0+ | [Android 发布列表（`.apk`）](https://github.com/murongg/cove/releases?q=%22Cove+Mobile+android%22) |

> 桌面端（`v*.*.*`）与移动端（`ios-v*`、`android-v*`）采用独立版本轨道，并在运行时自动协商协议兼容性。桌面端与 Android 端均内置应用内自动更新。

### 从源码构建

**环境要求：**
- [Go](https://go.dev/dl/)（与 `go.mod` 版本匹配）
- 已安装 `git` 且位于 `PATH` 中（如需创建 PR，建议同时安装 [`gh`](https://cli.github.com/)）
- 至少安装一款上述本地 CLI 编程 Agent

```sh
git clone https://github.com/murongg/cove.git
cd cove

# 直接运行 Cove
CGO_ENABLED=0 go run .

# 或编译独立可执行文件
CGO_ENABLED=0 go build -o cove .
```

### 使用 WSL 中的 Agent CLI

在 Windows 上，Cove 会优先查找各 Agent 的 Windows 可执行文件，找不到时再查找默认 WSL 发行版中的 CLI。在 WSL 中安装并登录后，打开 Cove 的 **设置 → Agent → 重新检测**。如果 CLI 安装在其他发行版，可以用 `wsl.exe --set-default <发行版名>` 切换默认发行版。请在相应的发行版中更新 CLI。

Windows Git 和 Linux Git 共用链接工作树时，两边都需要能解析其 Git 元数据路径。较新的 Git 版本支持为这种场景使用相对路径链接。

## 移动端实时同步与无界面模式（`cove serve`）

你可以在手机上的 **Cove Mobile** 实时查看 Agent 输出、处理权限审批并浏览代码变更：

1. **桌面端一键开启：** 打开 **设置 → 远程与手机 → 手机端局域网实时同步**，打开开关后用手机扫码配对。
2. **通过 Tailscale 跨网访问（4G/5G）：** Cove 会自动检测本机 Tailscale，并在配对二维码中优先广播 Tailscale 地址或 `tailscale serve` HTTPS 域名。完整配置步骤请参阅 [docs/zh-CN/tailscale-setup.md](docs/zh-CN/tailscale-setup.md)。
3. **通过自定义地址 / TCP 端口转发（`frp`、SSH、Cloudflare Tunnel、反向代理）：** 如果你已经用 `frp`、`ssh -R`、Cloudflare Tunnel 或 Nginx/Caddy 把本机 `8420` 端口映射到公网，直接在 **设置 → 远程与手机 → 自定义地址 / 端口转发** 填入外部地址（如 `https://home.example.com` 或 `1.2.3.4:18420`，命令行模式使用 `--public-host`），即可一键生成直连配对二维码。
4. **通过自建中转服务器免 VPN 直连（任意网络）：** Cove 仍运行在你自己的电脑上，在公网 VPS 启动无状态的 `cove-serve relay` 即可通过出站 WebSocket/`yamux` 反向隧道透传手机请求，手机端无需安装或开启任何 VPN。可在 **设置 → 远程与手机 → 自建中转服务器** 配置，或为 `cove-serve` 传入 `--relay` 与 `--relay-secret`。完整部署指南（含 Caddy / Nginx / systemd 示例）请参阅 [docs/zh-CN/relay-setup.md](docs/zh-CN/relay-setup.md)。
5. **无界面常驻守护进程：** 在 Mac mini、Linux 主机或 Windows 电脑上无 GUI 运行。一键脚本会优先下载裁剪掉 GUI 依赖的轻量级 `cove-serve` 二进制（由 `cmd/cove-serve` 编译，旧版本自动回退至完整包），完成 SHA-256 校验并配置开机自启（Linux `systemd` / macOS `launchd` / Windows 任务计划程序）：

```sh
# macOS / Linux — 一键安装并启动后台服务
curl -fsSL https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.sh | sh

# 指定仓库目录、监听地址，或一键卸载
curl -fsSL https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.sh | sh -s -- --addr 0.0.0.0:8420 --repo ~/code/my-project
curl -fsSL https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.sh | sh -s -- --uninstall
```

```powershell
# Windows（PowerShell 5.1+ / pwsh）— 一键安装并注册后台自启任务
irm https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.ps1 | iex

# 指定仓库目录、监听地址，或一键卸载
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.ps1))) -Addr 0.0.0.0:8420 -Repo C:\code\my-project
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.ps1))) -Uninstall
```

也可以手动运行 `cove serve`：

```sh
# 启动无界面远程服务并打印一次性配对码
cove serve --addr 0.0.0.0:8420 --repo /path/to/your/repo

# 生成 macOS LaunchAgent plist 配置以支持开机自启
cove serve --print-launchd
```

添加 `--no-tailscale` 可仅广播局域网地址；配置 `--apns-key`、`--apns-key-id` 与 `--apns-team-id` 可启用 iOS APNs 原生推送通知。

## 快捷键

| 快捷键 | 功能 |
| :--- | :--- |
| `CmdOrCtrl+K` | 打开 / 关闭命令面板 |
| `CmdOrCtrl+T` / `CmdOrCtrl+N` | 在当前焦点分屏中新建空白 Worktree 对话标签页 |
| `CmdOrCtrl+W` | 关闭当前焦点分屏中的活动标签页 |
| `CmdOrCtrl+R` | 重命名当前标签页 |
| `CmdOrCtrl+1` … `CmdOrCtrl+9` | 切换到第 1–8 个标签页（`9` 跳转至最后一个标签页） |
| `CmdOrCtrl+[` / `CmdOrCtrl+]` | 在会话历史中后退 / 前进 |
| `CmdOrCtrl+\` | 切换左右分屏 |
| `CmdOrCtrl+B` | 显示 / 隐藏左侧边栏 |
| `CmdOrCtrl+D` | 显示 / 隐藏右侧变更与 Diff 面板 |
| `Ctrl+\`` | 显示 / 隐藏上滑式 `libghostty-vt` 嵌入式终端 |
| `CmdOrCtrl+=` / `-` / `0` | 放大、缩小或重置字体大小 |
| `CmdOrCtrl+,` | 打开 / 关闭设置页面 |
| `Enter` / `CmdOrCtrl+Enter` | 发送消息 / 在输入框内换行 |
| `Escape` | 关闭当前弹层、选择器或弹窗 |

## 项目结构

```text
cove/
├── main.go                 # 桌面应用入口、原生菜单栏与 CLI 分发（`--version`、`serve`）
├── assets/                 # 应用图标与 SVG 品牌资源
├── docs/                   # 使用文档（Tailscale、自建中转、隐私说明）
├── internal/
│   ├── agent/              # 本地 CLI Agent 流式运行器、ACP 进程池、Hook 服务与 CLI 更新器
│   ├── components/         # 可复用、领域无关的原生 UI 组件库（MyGo）
│   ├── config/             # 本地 JSON 偏好设置持久化
│   ├── core/               # 供 `cove serve` 使用的共享无界面核心引擎
│   ├── git/                # 基于系统 `git` 与 `gh` CLI 的纯 Go 封装
│   ├── i18n/               # 内嵌 8 种语言的 ARB/ICU 多语言词典
│   ├── process/            # 跨平台子进程管理
│   ├── remote/             # 移动端 HTTP/SSE 同步服务、二维码配对、Tailscale 探测与 APNs 推送
│   ├── ui/                 # Cove 桌面工作区视图、标签页、Diff 面板、设置与引导页
│   └── updater/            # 基于 GitHub Releases 的 SemVer + SHA-256 自动更新器
├── mobile/
│   ├── ios/                # 原生 SwiftUI iOS 客户端与 Live Activity 组件
│   └── android/            # 原生 Kotlin Jetpack Compose Android 客户端
└── scripts/                # macOS、Windows、iOS、Android 打包与发布脚本
```

## 开发与验证

```sh
# 编译与静态检查
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...

# 运行无头单元测试与 UI 交互测试
CGO_ENABLED=0 go test -v ./...

# 渲染浅色 / 深色模式 PNG 快照用于视觉走查
COVE_SCREENSHOT_DIR=/tmp/cove-shots CGO_ENABLED=0 go test -v ./internal/ui
```

设计规范和工程约定请参阅 [DESIGN.md](DESIGN.md) 与 [AGENTS.md](AGENTS.md)。

## 项目信息

Cove 采用 [MIT 许可证](LICENSE)。第三方组件沿用各自的许可证。

- [贡献指南](CONTRIBUTING.md)和[行为准则](CODE_OF_CONDUCT.md)
- [私密漏洞报告](SECURITY.md)
- [隐私与数据流](docs/zh-CN/privacy.md)
