package coveui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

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

func TestInboxAsyncFollowUp(t *testing.T) {
	for _, tc := range []struct {
		locale string
		finish bool
	}{{"zh-Hans", false}, {"en", true}} {
		t.Run(tc.locale, func(t *testing.T) {
			a, tt := newHeadlessApp(!tc.finish, tc.locale)
			defer a.Close()
			th := a.activeThread()
			th.IsDemo, th.Provider, th.Status, th.Workspace = false, ProviderCodex, StatusRunning, WorkspaceQuick
			m := &Message{ID: "fixture-turn", ThinkingLive: true}
			th.Title, th.Messages, th.runningMessage = "Sample question", []*Message{m}, m
			th.RunHandle = agent.NewRunHandle(func() {}, make(chan struct{})).WithSteer(func(string, []string) bool { return true })
			defer func() { th.RunHandle = nil }()
			a.NotifyApproval, a.NotifyComplete = false, false
			tt.SetWindowActive(true)
			a.goFlow("inbox")
			tt.Frame()
			a.applyAgentEvent(th, m, mockAsyncQuestion(), nil, false)
			tt.Frame()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			if !th.Unread || th.Status != StatusRunning || th.actionState() != "" {
				t.Fatal("optional question must leave the hidden chat running")
			}
			click(th.Title)
			if th.Unread {
				t.Fatal("opening the question should clear unread")
			}
			if tc.finish {
				a.applyAgentEvent(th, m, agent.Event{Kind: agent.EventDone}, nil, false)
				tt.Frame()
			}
			a.goFlow("inbox")
			tt.Frame()
			counts := countInboxItems(a.inboxItems())
			if counts[inboxAll] != 1 || counts[inboxFollowUp] != 1 || counts[inboxUnread] != 0 || !a.hasInboxItems() {
				t.Fatalf("unanswered question must survive reading, counts=%v pending=%d", counts, th.pendingAsyncQuestions())
			}
			click(a.t("inbox.followUp"))
			if !tt.HasText(a.tf("chat.pendingQuestions", map[string]any{"count": 1})) {
				t.Fatal("missing question badge")
			}
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				tt.Advance(5 * time.Second)
				tt.Advance(300 * time.Millisecond)
				savePNG(t, filepath.Join(dir, "inbox-async-"+tc.locale+".png"), tt.Image())
			}
			click(th.Title)
			if tc.finish {
				click(a.t("chat.questionSkip"))
			} else {
				click("2. Square")
				click(a.t("chat.questionSubmit"))
			}
			a.goFlow("inbox")
			tt.Frame()
			if th.pendingAsyncQuestions() != 0 || a.hasInboxItems() || len(a.inboxItems()) != 0 || !tt.HasText(a.t("inbox.empty")) {
				t.Fatal("resolved follow-up still in inbox")
			}
		})
	}
}

func TestInboxAsyncAlongsideApproval(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.NotifyApproval = false
	th := a.activeThread()
	th.IsDemo, th.Provider, th.Status = false, ProviderCodex, StatusRunning
	m := &Message{ID: "example", ThinkingLive: true}
	th.Messages, th.runningMessage = []*Message{m}, m
	other := &Thread{ID: "review", Status: StatusWaiting, Messages: []*Message{{Approvals: []*ApprovalCard{{ID: "sample", State: ApprovalPending}}}}}
	a.Threads = append(a.Threads, other)
	f := a.newFlow(a.Repos[0], "Example workflow", [4]config.AgentRole{})
	f.State = "build"
	f.Steps[flowFront] = config.FlowStep{ThreadID: th.ID, Running: true}
	f.Steps[flowBack] = config.FlowStep{ThreadID: other.ID, Running: true}
	a.goFlow("inbox")
	tt.Frame()
	a.applyAgentEvent(th, m, mockAsyncQuestion(), nil, false)
	tt.Frame()
	counts := countInboxItems(a.inboxItems())
	if a.flowStatus(f) != "authorize" || counts[inboxAll] != 2 || counts[inboxApprovals] != 1 || counts[inboxFollowUp] != 1 {
		t.Fatalf("another step's approval hid an independent follow-up: %v, %s", counts, a.flowStatus(f))
	}
}

func TestInboxSorting(t *testing.T) {
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	t.Run("blockingPriorityAndTimeOrder", func(t *testing.T) {
		a, tt := newHeadlessApp(false, "en")
		defer a.Close()
		tt.Frame()

		// Two flows and two threads in the blocking group with interleaved timestamps.
		flowFailed := a.newFlow(a.Repos[0], "Blocking failed flow", [4]config.AgentRole{})
		flowFailed.ID = "f-failed"
		flowFailed.State = "failed"
		flowFailed.History = []config.FlowEvent{
			{At: base.Add(5 * time.Second).Unix(), State: "build"},
			{At: base.Add(30 * time.Second).Unix(), State: "failed"},
		}

		flowConfirm := a.newFlow(a.Repos[0], "Blocking confirm flow", [4]config.AgentRole{})
		flowConfirm.ID = "f-confirm"
		flowConfirm.State = "confirm"
		flowConfirm.History = []config.FlowEvent{
			{At: base.Add(20 * time.Second).Unix(), State: "confirm"},
		}

		thAuth := &Thread{
			ID:           "t-auth",
			Title:        "Approval thread",
			Provider:     ProviderClaude,
			RepoID:       a.Repos[0].ID,
			Status:       StatusWaiting,
			lastActivity: base.Add(40 * time.Second),
			Messages:     []*Message{{ID: "m-auth", Approvals: []*ApprovalCard{{ID: "ap-1", State: ApprovalPending}}}},
		}
		thInput := &Thread{
			ID:           "t-input",
			Title:        "Input thread",
			Provider:     ProviderCodex,
			RepoID:       a.Repos[0].ID,
			Status:       StatusWaiting,
			lastActivity: base.Add(35 * time.Second),
		}

		// Non-blocking actionable items with newer timestamps than all blocking items.
		flowAccept := a.newFlow(a.Repos[1], "Review accept flow", [4]config.AgentRole{})
		flowAccept.ID = "f-accept"
		flowAccept.State = "accept"
		flowAccept.History = []config.FlowEvent{
			{At: base.Add(100 * time.Second).Unix(), State: "accept"},
		}
		thAsync := &Thread{
			ID:           "t-async",
			Title:        "Async follow-up thread",
			Provider:     ProviderCodex,
			Workspace:    WorkspaceQuick,
			Status:       StatusReady,
			lastActivity: base.Add(90 * time.Second),
			Messages: []*Message{{
				ID: "m-async",
				LiveQuestions: []*QuestionCardState{{
					ID:             "async-1",
					ReplyAsMessage: true,
					Questions:      []agent.QuestionItem{{Prompt: "Pick a synthetic option"}},
				}},
			}},
		}

		// Unread threads with the newest timestamps overall must still sort last.
		thUnreadNew := &Thread{
			ID:           "t-unread-new",
			Title:        "Newest unread thread",
			Provider:     ProviderClaude,
			Workspace:    WorkspaceQuick,
			Status:       StatusReady,
			Unread:       true,
			lastActivity: base.Add(200 * time.Second),
		}
		thUnreadOld := &Thread{
			ID:           "t-unread-old",
			Title:        "Older unread thread",
			Provider:     ProviderCodex,
			Workspace:    WorkspaceQuick,
			Status:       StatusReady,
			Unread:       true,
			lastActivity: base.Add(150 * time.Second),
		}

		a.Threads = append(a.Threads, thUnreadOld, thInput, thAsync, thUnreadNew, thAuth)
		items := a.inboxItems()
		got := make([]string, len(items))
		for i, item := range items {
			got[i] = item.key
		}
		want := []string{
			"chat-t-auth",       // blocking (authorize), +40s
			"chat-t-input",      // blocking (input), +35s
			"flow-f-failed",     // blocking (failed), +30s
			"flow-f-confirm",    // blocking (confirm), +20s
			"flow-f-accept",     // non-blocking (accept), +100s
			"chat-t-async",      // non-blocking (async), +90s
			"chat-t-unread-new", // unread, +200s
			"chat-t-unread-old", // unread, +150s
		}
		if !slices.Equal(got, want) {
			t.Fatalf("inboxItems order mismatch:\ngot:  %v\nwant: %v", got, want)
		}
		if !items[2].updatedAt.Equal(base.Add(30 * time.Second)) {
			t.Fatalf("flow updatedAt should use last History At, got %v", items[2].updatedAt)
		}
	})

	t.Run("allBlockingStatesRankBeforeNonBlocking", func(t *testing.T) {
		a, tt := newHeadlessApp(false, "en")
		defer a.Close()
		tt.Frame()

		blockingStates := []string{"failed", "conflict", "authorize", "confirm", "input", "quota", "ciFail"}
		for i, st := range blockingStates {
			f := a.newFlow(a.Repos[0], "Blocking "+st, [4]config.AgentRole{})
			f.ID = "blk-" + st
			f.State = st
			f.History = []config.FlowEvent{{At: base.Add(time.Duration(i+1) * time.Second).Unix(), State: st}}
		}
		for i, st := range []string{"accept", "merge", "ciPass", "paused", "revise"} {
			f := a.newFlow(a.Repos[0], "Non-blocking "+st, [4]config.AgentRole{})
			f.ID = "non-" + st
			f.State = st
			// Newer than all blocking items.
			f.History = []config.FlowEvent{{At: base.Add(time.Duration(100+i) * time.Second).Unix(), State: st}}
		}
		a.Threads = append(a.Threads, &Thread{
			ID:           "u-1",
			Title:        "Unread chat",
			Provider:     ProviderCodex,
			Workspace:    WorkspaceQuick,
			Status:       StatusReady,
			Unread:       true,
			lastActivity: base.Add(500 * time.Second),
		})

		items := a.inboxItems()
		if len(items) != len(blockingStates)+5+1 {
			t.Fatalf("unexpected item count %d", len(items))
		}
		for i := range blockingStates {
			if inboxPriority(items[i].state) != 0 {
				t.Fatalf("item %d (%s, state=%s) should be blocking", i, items[i].key, items[i].state)
			}
		}
		for i := len(blockingStates); i < len(items)-1; i++ {
			if inboxPriority(items[i].state) != 1 {
				t.Fatalf("item %d (%s, state=%s) should be non-blocking actionable", i, items[i].key, items[i].state)
			}
		}
		if last := items[len(items)-1]; last.state != "unread" {
			t.Fatalf("last item should be unread, got %s (%s)", last.key, last.state)
		}
	})

	t.Run("threadStartedAtFallback", func(t *testing.T) {
		a, tt := newHeadlessApp(false, "en")
		defer a.Close()
		tt.Frame()

		f1 := a.newFlow(a.Repos[0], "Flow newer", [4]config.AgentRole{})
		f1.ID = "f-1"
		f1.State = "conflict"
		f1.History = []config.FlowEvent{
			{At: base.Add(10 * time.Second).Unix(), State: "build"},
			{At: base.Add(50 * time.Second).Unix(), State: "conflict"},
		}
		f2 := a.newFlow(a.Repos[0], "Flow older", [4]config.AgentRole{})
		f2.ID = "f-2"
		f2.State = "quota"
		f2.History = []config.FlowEvent{{At: base.Add(30 * time.Second).Unix(), State: "quota"}}

		t1 := &Thread{
			ID:           "t-1",
			Title:        "Live activity thread",
			Provider:     ProviderClaude,
			Status:       StatusWaiting,
			StartedAt:    base.Add(5 * time.Second),
			lastActivity: base.Add(40 * time.Second),
		}
		t2 := &Thread{
			ID:        "t-2",
			Title:     "StartedAt fallback thread",
			Provider:  ProviderCodex,
			Status:    StatusWaiting,
			StartedAt: base.Add(20 * time.Second),
		}
		a.Threads = append(a.Threads, t2, t1)

		items := a.inboxItems()
		got := make([]string, len(items))
		for i, item := range items {
			got[i] = item.key
		}
		want := []string{"flow-f-1", "chat-t-1", "flow-f-2", "chat-t-2"}
		if !slices.Equal(got, want) {
			t.Fatalf("mixed flow/thread order mismatch:\ngot:  %v\nwant: %v", got, want)
		}
	})

	t.Run("missingAndEqualTimestampsStable", func(t *testing.T) {
		a, tt := newHeadlessApp(false, "en")
		defer a.Close()
		tt.Frame()

		// Flows with no History / zero At.
		fNoHistB := a.newFlow(a.Repos[0], "No history B", [4]config.AgentRole{})
		fNoHistB.ID = "b"
		fNoHistB.State = "failed"
		fNoHistB.History = nil

		fZeroAtA := a.newFlow(a.Repos[0], "Zero At A", [4]config.AgentRole{})
		fZeroAtA.ID = "a"
		fZeroAtA.State = "confirm"
		fZeroAtA.History = []config.FlowEvent{{At: 0, State: "confirm"}}

		// Equal non-zero timestamps across flow and thread.
		fTie := a.newFlow(a.Repos[0], "Tie flow", [4]config.AgentRole{})
		fTie.ID = "tie"
		fTie.State = "ciFail"
		fTie.History = []config.FlowEvent{{At: base.Unix(), State: "ciFail"}}

		tTie := &Thread{
			ID:           "tie",
			Title:        "Tie thread",
			Provider:     ProviderCodex,
			Status:       StatusWaiting,
			lastActivity: base,
		}
		tZeroB := &Thread{ID: "b", Title: "Zero thread B", Provider: ProviderClaude, Status: StatusWaiting}
		tZeroA := &Thread{ID: "a", Title: "Zero thread A", Provider: ProviderCodex, Status: StatusWaiting}
		tUnreadB := &Thread{ID: "u-b", Title: "Unread zero B", Provider: ProviderCodex, Workspace: WorkspaceQuick, Status: StatusReady, Unread: true}
		tUnreadA := &Thread{ID: "u-a", Title: "Unread zero A", Provider: ProviderCodex, Workspace: WorkspaceQuick, Status: StatusReady, Unread: true}

		a.Threads = append(a.Threads, tUnreadB, tZeroB, tTie, tZeroA, tUnreadA)

		first := a.inboxItems()
		second := a.inboxItems()
		got := make([]string, len(first))
		for i := range first {
			got[i] = first[i].key
			if first[i].key != second[i].key {
				t.Fatalf("unstable ordering between calls at %d: %s vs %s", i, first[i].key, second[i].key)
			}
		}
		want := []string{
			"chat-tie", // blocking, base ("chat-tie" < "flow-tie")
			"flow-tie", // blocking, base
			"chat-a",   // blocking, zero time (key asc)
			"chat-b",   // blocking, zero time
			"flow-a",   // blocking, zero time
			"flow-b",   // blocking, zero time
			"chat-u-a", // unread, zero time (key asc)
			"chat-u-b", // unread, zero time
		}
		if !slices.Equal(got, want) {
			t.Fatalf("missing/equal timestamp order mismatch:\ngot:  %v\nwant: %v", got, want)
		}
	})
}

func TestInboxThreadLastActivityUpdates(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.NotifyApproval, a.NotifyComplete = false, false

	past := time.Now().Add(-time.Hour)
	th := a.activeThread()
	th.IsDemo, th.Workspace, th.Status = false, WorkspaceQuick, StatusReady
	th.Title = "Synthetic activity thread"

	// 1. launchAgentTurnWithImages updates lastActivity.
	done := make(chan struct{})
	a.Runner = &captureRunner{finished: done}
	msg := &Message{ID: "m-launch"}
	th.Messages = []*Message{msg}
	th.lastActivity = past
	a.launchAgentTurnWithImages(th, msg, "synthetic prompt", nil)
	if !th.lastActivity.After(past) {
		t.Fatalf("launchAgentTurnWithImages did not advance lastActivity: %v <= %v", th.lastActivity, past)
	}
	<-done
	tt.Frame()
	if th.RunHandle != nil {
		<-th.RunHandle.Done()
		tt.Frame()
	}

	// 2. EventApproval updates lastActivity.
	m := &Message{ID: "m-events", ThinkingLive: true}
	th.Status, th.Messages, th.runningMessage = StatusRunning, []*Message{m}, m
	th.lastActivity = past
	a.applyAgentEvent(th, m, agent.Event{
		Kind:             agent.EventApproval,
		ApprovalID:       "ap-synth",
		ApprovalHeadline: "Run synthetic tool",
	}, nil, false)
	if !th.lastActivity.After(past) {
		t.Fatalf("EventApproval did not advance lastActivity: %v <= %v", th.lastActivity, past)
	}

	// 3. EventQuestions updates lastActivity.
	th.lastActivity = past
	a.applyAgentEvent(th, m, agent.Event{
		Kind:            agent.EventQuestions,
		QuestionRequest: &captureQuestionReply{pending: true},
		Questions:       []agent.QuestionItem{{Prompt: "Synthetic question"}},
	}, nil, false)
	if !th.lastActivity.After(past) {
		t.Fatalf("EventQuestions did not advance lastActivity: %v <= %v", th.lastActivity, past)
	}

	// 4. EventDone updates lastActivity.
	th.lastActivity = past
	a.applyAgentEvent(th, m, agent.Event{Kind: agent.EventDone}, nil, false)
	if !th.lastActivity.After(past) {
		t.Fatalf("EventDone did not advance lastActivity: %v <= %v", th.lastActivity, past)
	}

	// 5. handleHookEvent PreToolUse and Stop update lastActivity.
	th.lastActivity = past
	a.handleHookEvent(agent.HookEvent{ThreadID: th.ID, EventName: "PreToolUse", ApprovalID: "hook-ap", ToolName: "Bash", Command: "echo ok"})
	tt.Frame()
	if !th.lastActivity.After(past) {
		t.Fatalf("hook PreToolUse did not advance lastActivity: %v <= %v", th.lastActivity, past)
	}
	th.Status = StatusRunning
	th.lastActivity = past
	a.handleHookEvent(agent.HookEvent{ThreadID: th.ID, EventName: "Stop"})
	tt.Frame()
	if !th.lastActivity.After(past) {
		t.Fatalf("hook Stop did not advance lastActivity: %v <= %v", th.lastActivity, past)
	}
}
