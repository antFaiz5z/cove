<div align="center">
  <img src="assets/logo.svg" alt="Cove Logo" width="88" height="88" />
  <h1>Cove</h1>
  <p><strong>A lightweight, pure-Go native desktop workspace for running and reviewing multiple AI coding agents in parallel across isolated Git worktrees.</strong></p>

  <p>
    <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
  </p>

  <p>
    <a href="https://github.com/murongg/cove/releases/latest"><img src="https://img.shields.io/github/v/release/murongg/cove?sort=semver&label=Release" alt="Latest Release" /></a>
    <img src="https://img.shields.io/badge/Go-Pure%20Go%20%7C%20CGO__ENABLED%3D0-00ADD8?logo=go&logoColor=white" alt="Pure Go Zero CGO" />
    <a href="https://github.com/murongg/cove/releases/latest"><img src="https://img.shields.io/badge/Desktop-macOS%20%7C%20Linux%20%7C%20Windows-11131A" alt="Desktop Platforms" /></a>
    <a href="https://testflight.apple.com/join/egc2MqMT"><img src="https://img.shields.io/badge/iOS-TestFlight-0A84FF?logo=apple&logoColor=white" alt="iOS TestFlight" /></a>
    <a href="https://github.com/murongg/cove/releases?q=%22Cove+Mobile+android%22"><img src="https://img.shields.io/badge/Android-APK-3DDC84?logo=android&logoColor=white" alt="Android APK" /></a>
  </p>

  <br />

  <img src="assets/banner.png" alt="Cove Desktop and Mobile Companion Workspace" width="100%" />
</div>

---

## Overview

Cove brings your local CLI coding agents together in a fast, GPU-rendered native desktop application built on [MyGo](https://github.com/egoist/mygo) — with **zero WebView**, **zero Electron**, and **`CGO_ENABLED=0`**.

Instead of juggling terminal tabs or risking branch conflicts when delegating tasks, Cove isolates each conversation in its own **Git worktree**, streams structured agent output and tool approvals inline, lets you review diffs side-by-side, and syncs live to native **iOS** and **Android** companion apps over LAN or Tailscale.

## Highlights

- **Parallel Git Worktree Isolation** — Spin up a fresh Git worktree and branch per task without stashing. Inspect changes, commit, push, and create pull requests (via `git` and `gh`) directly from the workspace.
- **GitHub PRs and CI** — Sign in with `gh` to discover open GitHub.com PRs by worktree branch, including PRs created outside Cove. Click the PR number to open GitHub or its status icon for checks, failed Actions logs, unresolved reviews, agent fixes, reruns and post-merge cleanup. After a recognized push or PR creation, the initiating chat shows the CI result and commit SHA. Older linked pushes are checked for up to 24 hours.
- **Local CLI Coding Agents** — Auto-detects installed CLIs on your `PATH`, streams thinking/tool/plan/usage updates, supports session resume, model & thinking-effort pickers, image/file attachments, inline tool approval cards, and built-in CLI update checks.
- **Session titles** — Cove starts with the first prompt and uses the title your CLI reports when available. No extra model request is made. Press `Cmd/Ctrl+R` to name a session across tabs and the sidebar. Clear the name to follow the agent’s title again.
- **Multi-Tab & Split-Pane Workflow** — Organize active worktrees across tabs (pin, color-tag, rename, drag-reorder), open side-by-side split panes (`Cmd/Ctrl+\`), and jump anywhere with the `Cmd/Ctrl+K` Command Palette.
- **Built-in Diff Inspector & Embedded Terminal** — Review changes in a collapsible Unified/Split diff inspector (`Cmd/Ctrl+D`) and pop up a worktree-scoped native `libghostty-vt` terminal tray (`Ctrl+\``) whenever you need a shell.
- **Native Mobile Companion & Headless Daemon** — Pair **Cove Mobile** (native SwiftUI for iOS 18+ with Live Activities & Face ID, native Kotlin Jetpack Compose for Android 8.0+) via QR code over LAN, [Tailscale](docs/en/tailscale-setup.md), or a [self-hosted relay](docs/en/relay-setup.md) (`cove-serve relay`, no VPN required), or run `cove serve` headless on an always-on host.
- **Polished Native UX & 8 Languages** — Light/Dark OKLCH themes, customizable UI/monospace fonts & zoom, SHA-256 verified in-app auto-updates, and full localization in **English**, **简体中文**, **繁體中文**, **日本語**, **한국어**, **Español**, **Français**, and **Deutsch**.

## Desktop orchestration

**Start a team chat.** Select **Single agent**, **Multi-agent**, or **Custom team** when creating a chat. The mode is locked once the chat is created. Existing single-agent chats stay single-agent even with multiple mentions. In team mode, type `@` to choose an agent or saved role. Open the role library under **Custom team** to search, create, edit, delete, or add roles to the team. Removing a member keeps the role in the library. Select **Review roles**, check the repository and branch, then plan or dispatch. Review the plan, integration, and final result on the task card in chat.

**Basic workflow.** A team started from an existing worktree defaults to its local branch. Review the plan and assignments before workers start in isolated Git worktrees. Team chat tasks can only be assigned to confirmed workers. Try `@Codex frontend, @Claude review the frontend` or assign a saved testing role with `@Tester run tests`. Confirm team assignments on desktop. Mobile clients cannot dispatch directly to a team chat.

**Continue development.** In the same team chat, repository and branch, the next round includes the most recent non-archived goal, status and brief test and review reports. If you kept an accepted local commit, the confirmation shows its ID. The next round can build on it without merging. If the selected branch already contains that commit, Cove uses the branch tip. Diverged histories stop the run. Full transcripts, attachments and uncommitted changes are excluded.

Use the workflow board to track parallel work. Open the inbox to review approvals, follow-ups, acceptance requests and unread chats.

- **Workflow worktrees** — Cove uses workflow records to hide internal sessions from the project list, existing worktree picker and default command palette. Files and branches stay on disk. Open member chats from run details or search in the sidebar or command palette.
- **Graph zoom** — Click `−` or `+` above the graph, pinch on a trackpad, or hold `Cmd` / `Ctrl` while scrolling. Click the percentage to reset to 100%.

1. Add a local Git repository with at least one commit and enable an installed, authenticated CLI in **Agents → My agents**. The gauge at the bottom of the rail shows usage for tracked providers.
2. Open **Orchestration → New workflow**. Pick a local base branch and describe the goal and acceptance criteria. You can also start from the latest user message in a Git session. Assign the four positions to enabled agents or saved roles with their own model and instructions. Create roles in **Agents → Roles**. In **Agents → Team**, choose a workflow to review assignments, reassign eligible tasks or open member chats.
   - **Orchestration → Templates** offers parallel or backend-first development. You can also reuse a completed workflow. Check the copied assignments, dependencies and local command before starting fresh sessions.
3. Optionally enter a local check such as `go test ./...` for a trusted repository. Cove runs it in the integration checkout, splitting arguments on whitespace without shell quoting, pipes or redirection. Keep secrets out of saved commands.
4. Choose **Plan first** for 1–12 proposed tasks, or **Plan manually** to write them yourself. **Start development** keeps the frontend/backend shortcut. In **Edit plan**, add, delete or reorder tasks, assign roles and toggle dependencies. Saving rejects cycles. Check the assignments before confirming.
   - Each workflow runs up to two development tasks by default. Choose 1–12 slots. Ready tasks fill free slots in list order and each gets its own worktree. Pause to reassign. Rerun before integration. Only tasks without dependents can be skipped, and one task must remain in the batch. Skipped changes stay out of integration.
   - **All runs** limits simultaneous development tasks across workflows. The default is unlimited. A per-workflow token budget pauses new automatic steps when reported usage reaches the limit. Raise the limit to resume. Unreported usage and running tasks can exceed the budget.
   - The coordinator chat includes a live task card with progress, dependencies and pending decisions. Click a node to inspect the session, tool activity and changes. In run details, select a member with `@` or type `@taskID message` in the coordinator input. Busy sessions queue messages. Expand **Activity** to see the last 300 events. Pause a planned workflow during development to add tasks or change later dependencies. Positions through the last assigned worktree stay fixed.
   - Quota fallback is off by default. If enabled, a different provider can take over once per step after a quota or rate-limit error, in the same worktree. Only choose a provider allowed to receive the task context, role instructions and prior output.
   - On restart, Cove reconnects to journaled background runs when available. Other unfinished tasks pause. Use **Resume** to continue in the original checkout with saved session context. Completed work is preserved. Commits and merges still require confirmation.
5. Inspect each batch before confirming. Cove commits all non-ignored changes on each worker branch and merges them into an isolated checkout. Downstream work starts from the integrated commit. Resolve and commit any conflicts in that checkout before retrying.
6. After the last batch, a configured local check must exit successfully within 15 minutes. The designated tester (by default, the coordinator) runs tests and the reviewer inspects the changes. Both must explicitly report success. Test failures with a known owner can trigger up to two automatic repair turns. For review findings, inspect the report, select a task and assign the fix. Repair commits require confirmation by default. **Commit this fix and re-review automatically** authorizes one commit of all non-ignored changes in the integration checkout after that turn, followed by verification, testing and review. Pausing, restarting or launching another agent turn in that checkout revokes the authorization. For failed local checks or CI, select the task and describe the failure to request changes.
   - Open **Results** for the test and review reports. Select a file to compare the base commit with the reviewed commit.
7. After acceptance, keep the branch or fast-forward a clean local base to the reviewed commit. For a GitHub.com origin and authenticated `gh`, check the target and title before confirming **Push and create PR**. Use **Refresh CI** for manual updates. Confirm a merge only when GitHub reports a clean, passing PR matching the reviewed commit. If GitHub reports no checks, refresh later or inspect the PR on GitHub. Reviewed and accepted CI fixes can be pushed to the original PR.

Roles and workflows are stored in local preferences. The coordinator receives role names and IDs. Selected CLIs receive the goal, role instructions and relevant upstream outputs. Cancellation and archival preserve worktrees and branches. Open **All states → Archived** to inspect and confirm individual worktree removals.

## Supported Coding Agents

Cove wraps your existing local agent CLIs — bring your own accounts, keys, and subscriptions:

| Agent | CLI Binary | Description |
| :--- | :---: | :--- |
| **Claude Code** | `claude` | Anthropic Claude Code CLI for multi-file edits & terminal runs |
| **Codex CLI** | `codex` | OpenAI Codex CLI for autonomous coding & patch generation |
| **Antigravity** | `agy` | Antigravity agentic coding & multi-agent orchestration CLI |
| **OpenCode** | `opencode` | Open-source multi-provider coding CLI with ACP & BYOK model support |
| **MiMo Code** | `mimo` | Xiaomi's coding CLI with ACP support. Sign in with `mimo auth login`. |
| **Hermes** | `hermes` | Nous Research autonomous coding agent with ACP, persistent memory & skills |
| **ZCode** | `zcode` | Z.ai open-source coding agent harness for GLM models with app-server streaming |
| **Pi** | `pi` | Extensible coding agent with local sessions and configurable models |
| **Grok Build** | `grok` | Grok Build coding agent CLI |
| **Oh My Pi** | `omp` | Extensible coding agent with configurable models and tool permissions over ACP |
| **CodeBuddy** | `codebuddy` | Tencent coding CLI with session resume and tool approvals over ACP |
| **Cursor Agent** | `cursor-agent` | Legacy Cursor CLI with Agent, Ask and Plan modes over ACP |
| **GitHub Copilot CLI** | `copilot` | [Copilot ACP](https://docs.github.com/en/copilot/reference/copilot-cli-reference/acp-server) with session commands and skills |
| **Qwen Code** | `qwen` | [Qwen Code](https://github.com/QwenLM/qwen-code) with workspace models and commands over ACP |
| **Kiro** | `kiro-cli` | [Kiro ACP](https://kiro.dev/docs/cli/acp/) with session loading and command discovery |
| **Cline** | `cline` | [Cline CLI](https://github.com/cline/cline/blob/main/docs/cli/cli-reference.mdx) with local sessions and Plan and Act modes |

For the [unified Grok Build CLI](https://docs.grok.com/build/whats-new) (`grok` 2.x), choose **Grok Build**. If both names point to the same executable, Cove detects it as Grok Build.

For the standalone legacy CLI, run `cursor-agent login`, then re-detect agents in **Settings → Agents** and select **Cursor Agent**. After a session starts or resumes, type `/` to see commands advertised by that session. Cove forwards the command and arguments together. Use the CLI terminal for interactive commands that ACP does not list. The legacy CLI supports session resume but does not advertise session forking.

For Copilot, Qwen Code, Kiro and Cline, install and sign in to the CLI first, then re-detect it in **Settings → Agents**. Cove starts `copilot --acp`, `qwen --acp`, `kiro-cli acp` or `cline --acp` in the worktree. Each CLI controls its own permissions. Session resume depends on the installed CLI. Cove does not offer session forks for these four agents.

After starting or loading a chat, type `/` to see the session’s commands. Cove forwards standard ACP commands with their arguments. Kiro’s extension also accepts commands with a single value, such as `/effort high`. Use the terminal for interactive pickers, sign-in, Kiro commands requiring structured arguments, and CLI-only commands. Cline uses the local session backend. When it advertises the corresponding modes, `/plan` and `/act` switch modes and send any following text as the prompt.

### Goal mode

Click the target beside the attachment button or type `/goal`. The **Goal mode** chip appears below the text, and the editor shows only the objective. Click × to keep the draft as a regular message without changing a saved goal. The agent decides when to continue and when to stop.

**Codex** reports the objective and status above the composer. Use `/goal` to check a saved goal, `/goal pause` to pause, `/goal resume` to continue or `/goal clear` to remove it. Use Stop to interrupt the current turn immediately.

Grok Build and OpenCode (2.4.6+ with goal metadata) can also report live goal state. Claude Code reports goal changes through CLI acknowledgments. Cove labels completion as an estimate after a successful model turn with no pending background tasks. A later goal check can reopen it. Expand the status bar for the full objective, reported token usage and latest check when available. Cove restores the last snapshot on reopen. An idle goal is not running.

For Codex, enable usage tracking and click the refresh icon on a usage-limited goal to request one automatic resume. Cove waits for a successful quota poll with capacity in every reported window, then checks the goal again with Codex. A new turn, session switch or app restart cancels this request. Budget limits require manual action.

For other agents, click the **Goal mode** label to see this session’s goal commands. Press Esc to close the menu and keep your draft. Commands queue while the agent is busy. The CLI version, configuration and installed plugins determine what works.

| Agent | Goal shortcuts |
| --- | --- |
| Claude Code, CodeBuddy | Check status and clear |
| OpenCode, Hermes, Qwen Code, DeepSeek Harness, Oh My Pi, Pi (with goal extension) | Check status, pause, resume and clear |
| Kimi | Check status, pause, resume and cancel with `/goal cancel` |
| Grok Build | Check status, pause and resume. The live goal bar also offers clear. |
| Kiro, MiMo Code | Clear |
| ZCode | Resume |
| GitHub Copilot CLI | Use `/goal` or the advertised `/autopilot` alias and turn it off with `off` |
| Cline (with goal plugin) | Check status with `/goal status` and turn off with `/goal off` |
| Antigravity, Cursor Agent | Send a goal when the session offers `/goal` |
| Factory Droid | Start Missions with `/missions`, then provide the objective separately |

When a command is unavailable in chat, choose **Open in TUI**. The target in the terminal toolbar lets you insert a command for review. Press Enter to submit it yourself. Multiline goals are copied instead. Check the CLI’s command list first, especially for plugins and older versions.

## Download & Installation

### Desktop ([Latest Release](https://github.com/murongg/cove/releases/latest))

Open **Assets** on the latest release and choose the file for your system. The release includes `SHA256SUMS.txt` for verification.

| Platform | Architecture | Asset suffix |
| :--- | :--- | :--- |
| **macOS** | Apple Silicon (`arm64`) | `-macos-arm64.dmg` or `-macos-arm64.zip` |
| **macOS** | Intel (`amd64`) | `-macos-amd64.dmg` or `-macos-amd64.zip` |
| **Windows** | `amd64` | `-windows-amd64-setup.exe`, `-windows-amd64.msi`, or portable `-windows-amd64.zip` |
| **Linux** | `amd64` | `-linux-amd64.tar.gz` |
| **Linux** | `arm64` | `-linux-arm64.tar.gz` |

### Mobile Companion

| Platform | Requirement | Download |
| :--- | :--- | :--- |
| **iOS** | iOS 18.0+ | [**Join TestFlight** (Recommended)](https://testflight.apple.com/join/egc2MqMT) · [GitHub Releases (`.ipa`)](https://github.com/murongg/cove/releases?q=%22Cove+Mobile+ios%22) |
| **Android** | Android 8.0+ | [Android Releases (`.apk`)](https://github.com/murongg/cove/releases?q=%22Cove+Mobile+android%22) |

> Desktop releases (`v*.*.*`) and mobile companion releases (`ios-v*`, `android-v*`) are versioned independently and negotiate compatibility at runtime. Both desktop and Android apps support in-app auto-updates.

### Build from Source

**Prerequisites:**
- [Go](https://go.dev/dl/) (matching `go.mod`)
- `git` installed and available on `PATH` (and optionally [`gh`](https://cli.github.com/) for creating pull requests)
- At least one supported CLI coding agent installed locally

```sh
git clone https://github.com/murongg/cove.git
cd cove

# Launch Cove directly
CGO_ENABLED=0 go run .

# Or compile a standalone binary
CGO_ENABLED=0 go build -o cove .
```

### Agent CLIs in WSL

On Windows, Cove looks for each supported agent CLI in your default WSL distribution when its Windows executable is unavailable. Install and sign in to the CLI inside WSL, then choose **Settings → Agents → Re-detect** in Cove. Use `wsl.exe --set-default <Distribution>` if you installed the CLI in a different distribution. Update WSL installations from within that distribution.

When sharing a linked worktree between Windows Git and Linux Git, both need to be able to resolve its Git metadata paths. Recent Git versions support relative links for this setup.

## Mobile Sync & Headless Mode (`cove serve`)

Cove can stream live agent sessions, tool approvals, and diffs to **Cove Mobile** on your phone:

1. **From Desktop:** Open **Settings → Remote & Mobile → Mobile LAN sync**, toggle it on, and scan the QR code from Cove Mobile.
2. **Over Tailscale (anywhere, 4G/5G):** Cove automatically detects your local Tailscale tailnet and advertises your Tailscale IP or `tailscale serve` HTTPS URL in the pairing QR code. See [docs/en/tailscale-setup.md](docs/en/tailscale-setup.md) for the step-by-step setup guide.
3. **Via Custom Address / Port Forwarding (`frp`, SSH, Cloudflare Tunnel, reverse proxy):** Already forwarding local port `8420` via `frp`, `ssh -R`, Cloudflare Tunnel, or Nginx/Caddy? Enter your external URL (e.g. `https://home.example.com` or `1.2.3.4:18420`) under **Settings → Remote & Mobile → Custom address / Port forwarding** (or pass `--public-host` to `cove-serve`) to generate a direct pairing QR code.
4. **Via Self-Hosted Relay (anywhere, no VPN):** Keep Cove running on your local computer and route mobile traffic through a lightweight stateless `cove-serve relay` server on your own VPS (`cove-serve relay` + outbound WebSocket/`yamux` reverse tunnel — no Tailscale or mobile VPN needed). Configure it in **Settings → Remote & Mobile → Self-hosted relay** or pass `--relay` / `--relay-secret` to `cove-serve`. See [docs/en/relay-setup.md](docs/en/relay-setup.md) for Caddy, Nginx, and systemd setup examples.
5. **Headless Daemon:** Run Cove on an always-on Mac mini, Linux box, or Windows host without a GUI. The one-click installers download the lightweight headless `cove-serve` binary (built from `cmd/cove-serve` with zero GUI dependencies, falling back to the full archive on older releases) and configure auto-start (`systemd` on Linux, `launchd` on macOS, Scheduled Task on Windows):

```sh
# macOS & Linux — one-click install & start background service
curl -fsSL https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.sh | sh

# Pass flags to register repos, customize the listen address, or uninstall
curl -fsSL https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.sh | sh -s -- --addr 0.0.0.0:8420 --repo ~/code/my-project
curl -fsSL https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.sh | sh -s -- --uninstall
```

```powershell
# Windows (PowerShell 5.1+ / pwsh) — one-click install & start Scheduled Task
irm https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.ps1 | iex

# Pass flags to register repos, customize the listen address, or uninstall
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.ps1))) -Addr 0.0.0.0:8420 -Repo C:\code\my-project
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/murongg/cove/main/scripts/install-serve.ps1))) -Uninstall
```

Or run `cove serve` manually:

```sh
# Start the headless remote server and print a one-time pairing code
cove serve --addr 0.0.0.0:8420 --repo /path/to/your/repo

# Generate a macOS LaunchAgent plist for auto-start on boot
cove serve --print-launchd
```

Use `--no-tailscale` to restrict pairing advertisements to LAN only, or configure `--apns-key`, `--apns-key-id`, and `--apns-team-id` for direct iOS APNs push notifications.

## Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `CmdOrCtrl+K` | Open or close the Command Palette |
| `CmdOrCtrl+T` / `CmdOrCtrl+N` | Open a new blank worktree chat tab in the focused pane |
| `CmdOrCtrl+W` | Close the active tab in the focused pane |
| `CmdOrCtrl+R` | Rename the active tab |
| `CmdOrCtrl+1` … `CmdOrCtrl+9` | Switch to tab 1–8 (or last tab with `9`) |
| `CmdOrCtrl+[` / `CmdOrCtrl+]` | Navigate back / forward through thread history |
| `CmdOrCtrl+\` | Toggle side-by-side split panes |
| `CmdOrCtrl+B` | Toggle the left sidebar |
| `CmdOrCtrl+D` | Toggle the right Changes & Diff inspector |
| `Ctrl+\`` | Toggle the slide-up `libghostty-vt` terminal tray |
| `CmdOrCtrl+=` / `-` / `0` | Increase, decrease, or reset font size |
| `CmdOrCtrl+,` | Open or close Settings |
| `Enter` / `CmdOrCtrl+Enter` | Submit prompt / insert a newline in the composer |
| `Escape` | Dismiss open overlays, pickers, or modals |

## Architecture

```text
cove/
├── main.go                 # Desktop entry point, native menus, CLI dispatch (`--version`, `serve`)
├── assets/                 # App icon and SVG branding assets
├── docs/                   # Guides (Tailscale, self-hosted relay, privacy)
├── internal/
│   ├── agent/              # Streaming runners for 8 local CLI agents, ACP pool, hook server, CLI updater
│   ├── components/         # Reusable, domain-agnostic native UI kit (MyGo)
│   ├── config/             # Atomic local JSON preferences
│   ├── core/               # Shared headless workspace engine used by `cove serve`
│   ├── git/                # Pure-Go wrappers around system `git` and `gh` CLIs
│   ├── i18n/               # Embedded ARB/ICU catalogs for 8 languages
│   ├── process/            # Cross-platform subprocess management
│   ├── remote/             # Mobile HTTP/SSE sync server, QR pairing, Tailscale detection, APNs
│   ├── ui/                 # Cove desktop workspace views, tabs, diff panel, settings, onboarding
│   └── updater/            # SemVer GitHub Releases auto-updater with SHA-256 verification
├── mobile/
│   ├── ios/                # Native SwiftUI iOS companion app & Live Activity widget
│   └── android/            # Native Kotlin Jetpack Compose Android companion app
└── scripts/                # macOS, Windows, iOS, and Android packaging scripts
```

## Development & Verification

```sh
# Static checks
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...

# Run deterministic headless unit & UI tests
CGO_ENABLED=0 go test -v ./...

# Render Light & Dark workspace PNG snapshots for visual inspection
COVE_SCREENSHOT_DIR=/tmp/cove-shots CGO_ENABLED=0 go test -v ./internal/ui
```

For design tokens and engineering conventions, see [DESIGN.md](DESIGN.md) and [AGENTS.md](AGENTS.md).

## Project information

Cove is distributed under the [MIT License](LICENSE). Third-party components retain their own licenses.

- [Contributing](CONTRIBUTING.md) and [Code of Conduct](CODE_OF_CONDUCT.md)
- [Private vulnerability reporting](SECURITY.md)
- [Privacy and data flow](docs/en/privacy.md)
