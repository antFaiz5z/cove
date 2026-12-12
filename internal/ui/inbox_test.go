package coveui

import (
	"os"
	"path/filepath"
	"testing"

	"cove/internal/agent"
	"cove/internal/config"
)

func TestInboxLiveUpdates(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	th := a.activeThread()
	m := &Message{ID: "fixture-turn", ThinkingLive: true}
	th.Status, th.IsDemo, th.Workspace = StatusRunning, false, WorkspaceQuick
	th.Title, th.Messages, th.runningMessage = "Fixture chat", []*Message{m}, m
	a.NotifyComplete = false
	tt.SetWindowActive(true)
	a.goFlow("inbox")
	tt.Frame()
	a.applyAgentEvent(th, m, agent.Event{Kind: agent.EventQuestions, QuestionRequest: &captureQuestionReply{pending: true},
		Questions: []agent.QuestionItem{{Prompt: "Choose a sample"}}}, nil, false)
	tt.Frame()
	if !tt.HasText(th.Title) || !tt.HasText(a.t("flow.input")) {
		t.Fatal("live question missing from previously empty inbox")
	}
	// Incoming questions also set the independent unread flag on hidden chats.
	a.setThreadUnread(th, false)
	tt.Frame()
	if !tt.HasText(a.t("flow.input")) {
		t.Fatal("reading the thread must not resolve the question")
	}
	if err := tt.Click(a.t("inbox.search")); err != nil {
		t.Fatal(err)
	}
	tt.Type("old-query")
	if !a.resolveLiveQuestion(th, m.LiveQuestions[0], nil, true) {
		t.Fatal("cancel question")
	}
	a.Sync()
	tt.Frame()
	if !tt.HasText(a.t("inbox.empty")) {
		t.Fatal("closed question still requests input")
	}
	a.applyAgentEvent(th, m, agent.Event{Kind: agent.EventDone}, nil, false)
	tt.Frame()
	if !th.Unread || !tt.HasText(th.Title) || !tt.HasText(a.t("inbox.unread")) {
		t.Fatal("completion behind the inbox should appear without an obsolete filter")
	}
}

func TestInbox(t *testing.T) {
	for _, tc := range []struct {
		name, locale string
		dark         bool
	}{
		{"dark", "zh-Hans", true}, {"light", "zh-Hans", false},
		{"compact-dark", "en", true}, {"compact-light", "en", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newHeadlessApp(tc.dark, tc.locale)
			defer a.Close()
			if tc.locale == "en" {
				tt.Resize(880, 580)
			}
			click := func(name string) {
				t.Helper()
				if err := tt.Click(name); err != nil {
					t.Fatal(err)
				}
			}
			shot := func(name string) {
				if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
					savePNG(t, filepath.Join(dir, "inbox-"+name+"-"+tc.name+".png"), tt.Image())
				}
			}
			canceled := a.newFlow(a.Repos[0], "Canceled fixture", [4]config.AgentRole{})
			canceled.State = "cancelled"
			archived := a.newFlow(a.Repos[0], "Archived fixture", [4]config.AgentRole{})
			archived.State, archived.Archived = "failed", true
			click(a.t("flow.inbox"))
			shot("empty")
			if tt.HasText(canceled.Goal) || tt.HasText(archived.Goal) || !tt.HasText(a.t("inbox.empty")) {
				t.Fatal("inactive runs and demo conversations should leave a clear inbox")
			}
			menu, ok := tt.Find(a.t("inbox.approvals"))
			empty, shown := tt.Find(a.t("inbox.empty"))
			if !ok || !shown || menu.X+menu.W >= empty.X {
				t.Fatal("empty inbox should retain its left category sidebar")
			}
			click(a.t("inbox.workspace"))
			if a.flow.page != "" {
				t.Fatal("workspace shortcut did not open chat")
			}
			click(a.t("flow.inbox"))
			click(a.t("inbox.center"))
			if a.flow.page != "center" {
				t.Fatal("missing board shortcut")
			}
			a.flow.search.Set("board-only-query")
			wait := &Thread{ID: "wait", Title: "检查示例项目的构建脚本", Provider: ProviderClaude, RepoID: a.Repos[0].ID, Status: StatusWaiting, Unread: true,
				Messages: []*Message{{ID: "request", Approvals: []*ApprovalCard{{ID: "approval", State: ApprovalPending}}}}}
			reply := &Thread{ID: "reply", Title: "确认导出字段", Provider: ProviderCodex, RepoID: a.Repos[1].ID, Status: StatusWaiting}
			unread := &Thread{ID: "update", Title: "整理接口文档", Provider: ProviderCodex, Workspace: WorkspaceQuick, Status: StatusReady, Unread: true}
			a.Threads = append(a.Threads, wait, reply, unread)
			f := a.newFlow(a.Repos[0], "更新示例项目的登录页", [4]config.AgentRole{})
			f.State = "confirm"
			review := a.newFlow(a.Repos[1], "验收示例主题切换", [4]config.AgentRole{})
			review.State = "accept"
			click(a.t("flow.inbox"))
			shot("items")
			for _, title := range []string{f.Goal, wait.Title, reply.Title, unread.Title} {
				if !tt.HasText(title) {
					t.Fatalf("missing %q", title)
				}
			}
			click(a.t("inbox.review"))
			if !tt.HasText(review.Goal) || tt.HasText(f.Goal) || tt.HasText(reply.Title) {
				t.Fatal("review category should only show work ready for review")
			}
			review.State = "done"
			a.Sync()
			tt.Frame()
			if !tt.HasText(a.t("inbox.categoryEmpty")) || tt.HasText(review.Goal) {
				t.Fatal("resolving a category should retain its selection and show a scoped empty state")
			}
			click(a.t("inbox.unread"))
			if tt.HasText(wait.Title) || !tt.HasText(unread.Title) {
				t.Fatal("unread category should not repeat pending approvals")
			}
			click(a.t("inbox.followUp"))
			if !tt.HasText(reply.Title) || tt.HasText(wait.Title) || tt.HasText(unread.Title) {
				t.Fatal("follow-up category should include requests for input")
			}
			click(a.t("inbox.approvals"))
			if !tt.HasText(f.Goal) || !tt.HasText(wait.Title) || tt.HasText(reply.Title) {
				t.Fatal("approval category should contain both workflows and chats")
			}
			click(a.t("tab.toggleSidebarLabel"))
			if tt.HasText(a.t("inbox.followUp")) || !tt.HasText(f.Goal) {
				t.Fatal("collapsing the sidebar should preserve the current list")
			}
			click(a.t("tab.toggleSidebarLabel"))
			click(f.Goal)
			if a.flow.page != "detail" || a.flow.selected != f {
				t.Fatal("wrong flow detail")
			}
			click(a.t("settings.back"))
			if a.flow.page != "inbox" || tt.HasText(reply.Title) || !tt.HasText(f.Goal) {
				t.Fatal("back from flow should return to the same inbox category")
			}
			click(a.t("inbox.all"))
			click(a.t("inbox.search"))
			tt.Type("absent-fixture")
			if tt.HasText(f.Goal) || !tt.HasText(a.t("inbox.noResults")) {
				t.Fatal("search should have its own empty state")
			}
			click(a.t("flow.clear"))
			click(unread.Title)
			if a.flow.page != "" || a.activeThread() != unread || unread.Unread || a.flow.search.Peek() != "board-only-query" {
				t.Fatal("opening an unread item should read only that chat and preserve the board search")
			}
			tt.SetWindowActive(true)
			click(a.t("flow.inbox"))
			if tt.HasText(unread.Title) || !wait.Unread || a.threadIsVisible(unread.ID) {
				t.Fatal("chat behind the inbox should not be treated as visible")
			}
			f.State = "build"
			f.Steps[1] = config.FlowStep{Running: true, ThreadID: wait.ID}
			a.Sync()
			tt.Frame()
			if tt.HasText(wait.Title) || !tt.HasText(f.Goal) || !tt.HasText(a.t("flow.authorize")) {
				t.Fatal("a flow approval should appear only once")
			}
			f.State, f.Steps[1].Running = "done", false
			wait.Status, wait.Unread = StatusReady, false
			wait.Messages[0].Approvals[0].State = ApprovalApproved
			reply.Status = StatusReady
			a.Sync()
			tt.Frame()
			if !tt.HasText(a.t("inbox.empty")) {
				t.Fatal("resolved work remained in inbox")
			}
		})
	}
}

func TestInboxUnreadBehindForegroundWindow(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	th := a.activeThread()
	th.IsDemo = false
	th.Status, th.Messages = StatusReady, nil
	th.Title = "Fixture notification"
	tt.SetWindowActive(true)
	a.goFlow("inbox")
	tt.Frame()
	a.markThreadUnreadAuto(th, false, false)
	tt.Frame()
	if !tt.HasText(th.Title) {
		t.Error("thread-only updates must refresh the inbox without a sidebar rebuild")
	}
	a.clearAutoUnreadVisibleThreads()
	if !th.Unread {
		t.Error("the conversation behind the inbox is still hidden on window activation")
	}
	a.setThreadUnread(th, false)
	tt.Frame()
	if !tt.HasText(a.t("inbox.empty")) {
		t.Error("reading the last conversation should clear the inbox")
	}
}
