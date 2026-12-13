# Changelog

All notable changes to Cove are documented in this file.

Each release across all tracks (`v*.*.*`, `ios-v*.*.*`, `android-v*.*.*`, and `mobile-v*.*.*`) prepends its entry here in a dedicated `chore(release): <tag>` commit before tagging.

## v0.30.0-beta.3 (2026-12-13)

Changes since `v0.29.3`.

- feat(desktop): polish workflow graph routing, pan, fit, and highlights
- feat(desktop): harden Flow orchestration state, prompts and delivery (#177)
- feat(desktop): rerun individual tasks after integration
- feat(ui): add Chat settings section with hook output toggle (#184)
- fix(desktop): retry interrupted workflow steps independently
- feat(desktop): let coordinators draft commits and pull requests
- feat(desktop): reuse teams and review coordinator task changes
- feat(agent): expose scoped collaboration tools for workflow runs
- fix(desktop): keep workflow coordinators in read-only planning
- fix(ui): auto-scroll workflow member conversation to latest message
- fix(ui): hide workflow worktrees and enable graph zoom
- feat(desktop): resume multi-agent workflows after merge conflicts
- fix(i18n): rename Agents directory first tab to Agents
- fix(ui): unify empty states across orchestration, agents, diff, and settings
- fix(ui): polish orchestration interactions, states, and motion
- docs(desktop): remove orchestration screenshots and image links
- fix(ui): align toast notifications with workflow pages and left rail
- fix(desktop): parse quoted check args and populate workflow PR body
- docs(desktop): show live workflow progress and team acceptance
- fix(desktop): isolate workflow state and recover interrupted runs
- feat(desktop): run multi-agent workflows from team chats
- feat(desktop): add multi-agent orchestration and a unified inbox

## v0.29.3 (2026-12-13)

Changes since `v0.29.2`.

- fix(agent): isolate Codex child thread notifications (#183)
- fix(agent): keep ZCode sessions alive for background subagents (#182)

## v0.29.2 (2026-12-13)

Changes since `v0.29.1`.

- fix(agent): respect OpenCode model reasoning options (#181)
- fix(agent): avoid guessed reasoning levels for custom Droid models (#180)
- fix(agent): only offer Kimi reasoning levels reported by the CLI (#179)
- fix(agent): preserve ZCode reasoning levels on model selection (#178)

## v0.29.1 (2026-12-13)

Changes since `v0.29.0`.

- fix(agent): harden ACP effort resolution, file URIs, and strict-schema fallbacks (#176)
- fix(agent): do not send Antigravity Orchestrator variants as reasoning effort (#174)
- fix(agent): use DSH-supported reasoning effort levels instead of xhigh (#175)
- fix(agent): avoid sending mode IDs to incompatible ACP mode config options (#173)
- fix(agent): conform ZCode app-server requests to strict schema (#172)

## v0.29.0 (2026-12-13)

Changes since `v0.28.0`.

- fix(ui): render Markdown images inside mixed paragraphs (#171)
- fix(ui): place last user message actions below the bubble (#170)
- feat(settings): add one-click CLI installation in Agents settings (#169)
- feat(ui): show Droid token multipliers in model pickers (#168)

## v0.28.0 (2026-12-12)

Changes since `v0.27.0`.

- fix(ui): keep quota summary labels on one line (#166)
- fix(ui): preserve icons and shortcuts in narrow menu rows (#165)
- fix(agent): retain the original error when a runner fails to start (#164)
- fix(ui): share sidebar and diff actions across workspace controls (#163)
- fix(i18n): localize agent switch accessibility labels (#162)
- fix(ui): use design weights for the Markdown preview toggle (#161)
- fix(ui): use the two-column model picker in new chats (#160)
- feat(chat): add goal mode across coding agents (#157)

## v0.27.0 (2026-12-12)

Changes since `v0.26.0`.

- fix(handoff): prioritize useful context and avoid duplicate history (#158)
- fix(ui): use brand colors for desktop agent icons (#156)
- perf(desktop): reduce rendering and memory costs in large workspaces (#155)
- feat(agent): support GitHub Copilot CLI, Qwen Code, Kiro and Cline (#154)
- fix(chat): keep activity from splitting streamed replies (#153)
- fix(desktop): notify users when agents ask questions (#152)
- fix(ui): preserve active chat sessions when switching to TUI (#151)

## v0.26.0 (2026-12-12)

Changes since `v0.25.0`.

- fix(sidebar): remember visibility and collapsed groups across restarts (#150)
- feat(agent): support the legacy Cursor Agent CLI over ACP (#149)
- feat(desktop): add per-chat speed controls for Codex, Claude and Hermes (#148)
- fix(ui): prevent model picker flicker when switching agents (#147)

## android-v0.6.0 (2026-12-12)

Changes since `android-v0.5.0`.

- fix(mobile): prevent duplicate pairings and revoke stale credentials (#144)
- fix(mobile): render Markdown images in chat paragraphs (#145)
- feat(desktop): monitor and stop Codex and Claude background tasks (#140)
- feat(chat): track agent questions across desktop and mobile (#137)
- feat(chat): group subagent activity under its parent tool (#139)
- fix(ui,mobile): refine unread lifecycle, sidebar menus, and mobile sync (#135)
- fix(agent): handle interactive questions across ACP and Pi (#133)
- feat(desktop): track GitHub PRs by worktree and CI results by chat (#129)
- feat(agent): use native session titles across Cove (#128)
- feat(desktop): add a setting for background chat tasks (#111)
- fix(codex): preserve Markdown lists in chat (#114)
- fix(remote): keep non-Git workspaces compatible with older iOS (#112)
- feat(agent): support all agent CLIs in WSL (#109)
- feat(remote): support custom external URL and port forwarding in Remote & Mobile settings (#102)
- feat(desktop): keep macOS agent chats running after quit (#105)
- feat(agent): add Oh My Pi and CodeBuddy support (#92)
- feat(agent): add Factory Droid (droid) support (#98)
- feat(remote): add self-hosted relay server, reverse tunnel, and Remote & Mobile settings (#93)
- feat(ui,git,core): support non-Git and multi-repo workspace folders (#94)

## ios-v0.6.0 (2026-12-12)

Changes since `ios-v0.5.0`.

- fix(mobile): prevent duplicate pairings and revoke stale credentials (#144)
- fix(mobile): render Markdown images in chat paragraphs (#145)
- feat(desktop): monitor and stop Codex and Claude background tasks (#140)
- feat(chat): track agent questions across desktop and mobile (#137)
- feat(chat): group subagent activity under its parent tool (#139)
- fix(ui,mobile): refine unread lifecycle, sidebar menus, and mobile sync (#135)
- fix(agent): handle interactive questions across ACP and Pi (#133)
- feat(desktop): track GitHub PRs by worktree and CI results by chat (#129)
- feat(agent): use native session titles across Cove (#128)
- fix(ios): keep Live Activities in sync and recover after dismissal (#123)
- feat(desktop): add a setting for background chat tasks (#111)
- fix(codex): preserve Markdown lists in chat (#114)
- fix(remote): keep non-Git workspaces compatible with older iOS (#112)
- feat(agent): support all agent CLIs in WSL (#109)
- feat(remote): support custom external URL and port forwarding in Remote & Mobile settings (#102)
- feat(desktop): keep macOS agent chats running after quit (#105)
- feat(agent): add Oh My Pi and CodeBuddy support (#92)
- feat(agent): add Factory Droid (droid) support (#98)
- feat(remote): add self-hosted relay server, reverse tunnel, and Remote & Mobile settings (#93)
- feat(ui,git,core): support non-Git and multi-repo workspace folders (#94)

## v0.25.0 (2026-12-12)

Changes since `v0.24.0`.

- fix(mobile): prevent duplicate pairings and revoke stale credentials (#144)
- feat(release): require changelog commit before tagging releases (#136)
- fix(mobile): render Markdown images in chat paragraphs (#145)
- fix(agent,ui): merge ACP free-form companion fields and collapse answered question cards (#142)
- feat(ui): add a searchable agent picker for new workspace chats (#143)
- feat(desktop): monitor and stop Codex and Claude background tasks (#140)
- feat(chat): track agent questions across desktop and mobile (#137)
- feat(chat): group subagent activity under its parent tool (#139)
- feat(chat): show tool outcomes, retries and expandable command output (#138)
- feat(chat): edit and resend the last user message (#141)
- fix(ui,mobile): refine unread lifecycle, sidebar menus, and mobile sync (#135)
- feat(desktop): add cross-agent handoff, review and verification (#134)
- fix(agent): handle interactive questions across ACP and Pi (#133)
