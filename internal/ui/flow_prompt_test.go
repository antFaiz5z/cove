package coveui

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"cove/internal/config"
)

func makeSyntheticDepReport(prefix, fill, suffix string, totalRunes int) string {
	head := []rune(prefix)
	tail := []rune(suffix)
	need := totalRunes - len(head) - len(tail)
	if need <= 0 {
		return prefix + suffix
	}
	fillRunes := []rune(fill)
	var b strings.Builder
	b.WriteString(prefix)
	for written := 0; written < need; {
		rem := need - written
		if rem >= len(fillRunes) {
			b.WriteString(fill)
			written += len(fillRunes)
		} else {
			b.WriteString(string(fillRunes[:rem]))
			written += rem
		}
	}
	b.WriteString(suffix)
	return b.String()
}

func TestFlowPromptBudgetElevenLongDependencies(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()

	role := config.AgentRole{Provider: "codex", Prompt: "Follow repository guidelines."}
	f := a.newFlow(a.Repos[0], "Integrate eleven worker slices", [4]config.AgentRole{role, role, role, role})

	depIDs := make([]string, 0, 11)
	tasks := make([]config.FlowTask, 0, 12)
	for idx := 1; idx <= 11; idx++ {
		id := fmt.Sprintf("w%02d", idx)
		depIDs = append(depIDs, id)
		thID := fmt.Sprintf("th-%s", id)
		report := makeSyntheticDepReport(
			fmt.Sprintf("START-%s: summary of changes.\n", id),
			"detail line for synthetic worker output. ",
			fmt.Sprintf("\nEND-%s\nCOVE_TEST_FAILED %s", id, id),
			20000,
		)
		if got := utf8.RuneCountInString(report); got != 20000 {
			t.Fatalf("fixture %s expected 20000 runes, got %d", id, got)
		}
		a.Threads = append(a.Threads, &Thread{
			ID:       thID,
			Provider: ProviderCodex,
			Messages: []*Message{{ID: "m-" + id, Text: report}},
		})
		tasks = append(tasks, config.FlowTask{
			ID:    id,
			Title: fmt.Sprintf("Worker slice %02d", idx),
			Role:  role,
			Step:  config.FlowStep{ThreadID: thID, Done: true},
		})
	}
	tasks = append(tasks, config.FlowTask{
		ID:        "fanin",
		Title:     "Combine all eleven worker outputs",
		Role:      role,
		DependsOn: depIDs,
	})
	f.Tasks = tasks

	prompt := a.flowPrompt(f, firstTask+11)
	if runes := utf8.RuneCountInString(prompt); runes > flowPromptBudget {
		t.Fatalf("fan-in prompt exceeded budget: got %d runes, want <= %d", runes, flowPromptBudget)
	}
	if !strings.Contains(prompt, flowDepTruncated) {
		t.Fatalf("expected truncation marker in fan-in prompt")
	}
	for idx := 1; idx <= 11; idx++ {
		id := fmt.Sprintf("w%02d", idx)
		title := stepTitle(a, f, firstTask+idx-1)
		if !strings.Contains(prompt, title) {
			t.Errorf("missing dependency title %q", title)
		}
		if !strings.Contains(prompt, "START-"+id) {
			t.Errorf("missing dependency head for %s", id)
		}
		if !strings.Contains(prompt, "COVE_TEST_FAILED "+id) {
			t.Errorf("missing trailing verdict and task ID for %s", id)
		}
	}
	wantScope := a.t("flow.scope") + "\n" + stepTitle(a, f, firstTask+11)
	if !strings.HasSuffix(prompt, wantScope) {
		t.Fatalf("scope must stay last and untruncated; suffix=%q", prompt[max(0, len(prompt)-len(wantScope)-40):])
	}

	// Verify flowTest fan-in over all 11 workers also stays within budget.
	testPrompt := a.flowPrompt(f, flowTest)
	if runes := utf8.RuneCountInString(testPrompt); runes > flowPromptBudget {
		t.Fatalf("flowTest prompt exceeded budget: got %d runes, want <= %d", runes, flowPromptBudget)
	}
	if !strings.Contains(testPrompt, a.t("flow.verdict")) {
		t.Fatalf("flowTest prompt missing verdict instruction")
	}
	for idx := 1; idx <= 11; idx++ {
		id := fmt.Sprintf("w%02d", idx)
		if !strings.Contains(testPrompt, stepTitle(a, f, firstTask+idx-1)) {
			t.Errorf("flowTest missing worker title for %s", id)
		}
		if !strings.Contains(testPrompt, "COVE_TEST_FAILED "+id) {
			t.Errorf("flowTest missing trailing verdict for %s", id)
		}
	}
}

func TestFlowPromptBudgetSingleDependencyCap(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()

	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Single dependency cap", [4]config.AgentRole{role, role, role, role})
	report := makeSyntheticDepReport(
		"HEAD-SINGLE-DEP\n",
		"middle content block. ",
		"\nTAIL-SINGLE-DEP\nCOVE_REVISE alpha",
		20000,
	)
	a.Threads = append(a.Threads, &Thread{
		ID:       "th-alpha",
		Provider: ProviderCodex,
		Messages: []*Message{{ID: "m-alpha", Text: report}},
	})
	f.Tasks = []config.FlowTask{
		{ID: "alpha", Title: "Alpha work", Role: role, Step: config.FlowStep{ThreadID: "th-alpha", Done: true}},
		{ID: "beta", Title: "Beta work", Role: role, DependsOn: []string{"alpha"}},
	}

	prompt := a.flowPrompt(f, firstTask+1)
	title := stepTitle(a, f, firstTask) + "\n"
	start := strings.Index(prompt, title)
	if start < 0 {
		t.Fatalf("missing dependency title %q", title)
	}
	afterTitle := prompt[start+len(title):]
	body, _, ok := strings.Cut(afterTitle, "\n\n")
	if !ok {
		t.Fatalf("expected scope section after dependency body")
	}
	if runes := utf8.RuneCountInString(body); runes > flowDepReportLimit {
		t.Fatalf("single dependency report exceeded per-dep limit: got %d runes, want <= %d", runes, flowDepReportLimit)
	}
	if !strings.Contains(body, "HEAD-SINGLE-DEP") || !strings.Contains(body, "COVE_REVISE alpha") {
		t.Fatalf("single dependency report lost head or trailing verdict")
	}
}

func TestFlowPromptBudgetCJKRuneCounting(t *testing.T) {
	a, _ := newHeadlessApp(false, "zh-Hans")
	defer a.Close()

	role := config.AgentRole{Provider: "codex", Prompt: "请严格遵守工程约束并保持测试确定性。"}
	f := a.newFlow(a.Repos[0], "整合十一个中文子任务的结果并验证预算上限", [4]config.AgentRole{role, role, role, role})

	depIDs := make([]string, 0, 11)
	tasks := make([]config.FlowTask, 0, 12)
	for idx := 1; idx <= 11; idx++ {
		id := fmt.Sprintf("cn-%02d", idx)
		depIDs = append(depIDs, id)
		thID := "th-" + id
		report := makeSyntheticDepReport(
			fmt.Sprintf("开头摘要-%s：已完成核心逻辑与单元测试。\n", id),
			"这是用于测试中文字符计数与预算控制的合成报告段落，包含标点与汉字。",
			fmt.Sprintf("\n结尾结论-%s\nCOVE_REVISE %s", id, id),
			20000,
		)
		if got := utf8.RuneCountInString(report); got != 20000 {
			t.Fatalf("CJK fixture %s expected 20000 runes, got %d", id, got)
		}
		a.Threads = append(a.Threads, &Thread{
			ID:       thID,
			Provider: ProviderCodex,
			Messages: []*Message{{ID: "m-" + id, Text: report}},
		})
		tasks = append(tasks, config.FlowTask{
			ID:    id,
			Title: fmt.Sprintf("中文子任务 %02d", idx),
			Role:  role,
			Step:  config.FlowStep{ThreadID: thID, Done: true},
		})
	}
	tasks = append(tasks, config.FlowTask{
		ID:        "merge-cn",
		Title:     "汇总全部中文子任务",
		Role:      role,
		DependsOn: depIDs,
	})
	f.Tasks = tasks

	prompt := a.flowPrompt(f, firstTask+11)
	if !utf8.ValidString(prompt) {
		t.Fatal("prompt contains invalid UTF-8 after CJK truncation")
	}
	runes := utf8.RuneCountInString(prompt)
	if runes > flowPromptBudget {
		t.Fatalf("CJK prompt exceeded rune budget: got %d runes, want <= %d", runes, flowPromptBudget)
	}
	if len(prompt) <= flowPromptBudget {
		t.Fatalf("expected CJK prompt byte length (%d) > rune budget (%d) to confirm rune-based accounting", len(prompt), flowPromptBudget)
	}
	for idx := 1; idx <= 11; idx++ {
		id := fmt.Sprintf("cn-%02d", idx)
		if !strings.Contains(prompt, stepTitle(a, f, firstTask+idx-1)) {
			t.Errorf("missing CJK dependency title for %s", id)
		}
		if !strings.Contains(prompt, "开头摘要-"+id) {
			t.Errorf("missing CJK dependency head for %s", id)
		}
		if !strings.Contains(prompt, "COVE_REVISE "+id) {
			t.Errorf("missing CJK dependency tail verdict for %s", id)
		}
	}
	wantScope := a.t("flow.scope") + "\n" + stepTitle(a, f, firstTask+11)
	if !strings.HasSuffix(prompt, wantScope) {
		t.Fatalf("CJK scope must stay last and untruncated")
	}
}

func TestFlowPromptBudgetExhaustedOmitsReportsWithMarker(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()

	role := config.AgentRole{Provider: "codex"}
	hugeGoal := strings.Repeat("G", flowPromptBudget)
	f := a.newFlow(a.Repos[0], hugeGoal, [4]config.AgentRole{role, role, role, role})

	a.Threads = append(a.Threads,
		&Thread{ID: "th-d1", Provider: ProviderCodex, Messages: []*Message{{ID: "m1", Text: "SECRET-BODY-ONE"}}},
		&Thread{ID: "th-d2", Provider: ProviderCodex, Messages: []*Message{{ID: "m2", Text: "SECRET-BODY-TWO"}}},
	)
	f.Tasks = []config.FlowTask{
		{ID: "d1", Title: "Dep one", Role: role, Step: config.FlowStep{ThreadID: "th-d1", Done: true}},
		{ID: "d2", Title: "Dep two", Role: role, Step: config.FlowStep{ThreadID: "th-d2", Done: true}},
		{ID: "final", Title: "Final task", Role: role, DependsOn: []string{"d1", "d2"}},
	}

	prompt := a.flowPrompt(f, firstTask+2)
	for _, idx := range []int{firstTask, firstTask + 1} {
		wantBlock := stepTitle(a, f, idx) + "\n" + flowDepOmitted
		if !strings.Contains(prompt, wantBlock) {
			t.Fatalf("expected omitted dependency block %q", wantBlock)
		}
	}
	if strings.Contains(prompt, "SECRET-BODY-ONE") || strings.Contains(prompt, "SECRET-BODY-TWO") {
		t.Fatalf("dependency report bodies should be omitted when budget is exhausted")
	}
	wantScope := a.t("flow.scope") + "\n" + stepTitle(a, f, firstTask+2)
	if !strings.HasSuffix(prompt, wantScope) {
		t.Fatalf("scope must remain last and untruncated even when budget is exhausted")
	}

	// Tight remaining budget (0 < perDep < flowDepMinReport): omit oversized report while keeping one that fits.
	fTight := a.newFlow(a.Repos[0], strings.Repeat("T", flowPromptBudget-420), [4]config.AgentRole{role, role, role, role})
	a.Threads = append(a.Threads,
		&Thread{ID: "th-short", Provider: ProviderCodex, Messages: []*Message{{ID: "ms", Text: "COVE_PASS"}}},
		&Thread{ID: "th-long", Provider: ProviderCodex, Messages: []*Message{{ID: "ml", Text: strings.Repeat("X", 5000)}}},
	)
	fTight.Tasks = []config.FlowTask{
		{ID: "short", Title: "Short dep", Role: role, Step: config.FlowStep{ThreadID: "th-short", Done: true}},
		{ID: "long", Title: "Long dep", Role: role, Step: config.FlowStep{ThreadID: "th-long", Done: true}},
		{ID: "join", Title: "Join task", Role: role, DependsOn: []string{"short", "long"}},
	}
	tightPrompt := a.flowPrompt(fTight, firstTask+2)
	if runes := utf8.RuneCountInString(tightPrompt); runes > flowPromptBudget {
		t.Fatalf("tight budget prompt exceeded budget: got %d runes, want <= %d", runes, flowPromptBudget)
	}
	if !strings.Contains(tightPrompt, stepTitle(a, fTight, firstTask)+"\nCOVE_PASS") {
		t.Fatalf("short dependency fitting within perDep should be preserved")
	}
	if !strings.Contains(tightPrompt, stepTitle(a, fTight, firstTask+1)+"\n"+flowDepOmitted) {
		t.Fatalf("oversized dependency under tight budget should be omitted with explicit marker")
	}
	if strings.Contains(tightPrompt, "XXXXX") {
		t.Fatalf("oversized dependency body leaked when perDep < flowDepMinReport")
	}
	wantTightScope := a.t("flow.scope") + "\n" + stepTitle(a, fTight, firstTask+2)
	if !strings.HasSuffix(tightPrompt, wantTightScope) {
		t.Fatalf("tight budget scope must remain last and untruncated")
	}
}

func TestFlowPromptSmallInputMatchesLegacyFormat(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()

	role := config.AgentRole{Provider: "codex", Prompt: "Role instructions"}
	f := a.newFlow(a.Repos[0], "Small goal", [4]config.AgentRole{role, role, role, role})
	f.PreviousRound = "Previous round notes"

	a.Threads = append(a.Threads,
		&Thread{ID: "th-plan", Provider: ProviderCodex, Messages: []*Message{{ID: "m-plan", Text: "Architecture overview"}}},
		&Thread{ID: "th-prev", Provider: ProviderCodex, Messages: []*Message{{ID: "m-prev", Text: "Handoff progress"}}},
		&Thread{ID: "th-dep", Provider: ProviderCodex, Messages: []*Message{{ID: "m-dep", Text: "Dependency finished\nCOVE_PASS"}}},
	)
	f.Steps[flowPlan] = config.FlowStep{ThreadID: "th-plan", ReportID: "m-plan", Done: true}
	f.Tasks = []config.FlowTask{
		{ID: "dep", Title: "Build API", Role: role, Step: config.FlowStep{ThreadID: "th-dep", Done: true}},
		{ID: "ui", Title: "Build UI", Role: role, DependsOn: []string{"dep"}, Step: config.FlowStep{Previous: "th-prev"}},
	}

	got := a.flowPrompt(f, firstTask+1)
	want := strings.Join([]string{
		a.t("flow.instruction.task"),
		role.Prompt + "\n" + a.t("team.previous") + "\n" + f.PreviousRound + "\n",
		a.t("flow.reference") + "\n" + f.Goal,
		"",
		a.t("flow.handoff"),
		"Handoff progress",
		stepTitle(a, f, flowPlan) + "\nArchitecture overview",
		stepTitle(a, f, firstTask) + "\nDependency finished\nCOVE_PASS",
		a.t("flow.scope") + "\n" + stepTitle(a, f, firstTask+1),
	}, "\n\n")
	if got != want {
		t.Fatalf("small input prompt changed:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	// Also verify flowFix with small reports stays identical to legacy format.
	f.Feedback = "Please fix edge case"
	f.RepairOwner = "dep"
	a.flow.verifyErrors = map[*config.Flow]string{f: "go test ./...\nFAIL"}
	a.Threads = append(a.Threads,
		&Thread{ID: "th-test", Provider: ProviderCodex, Messages: []*Message{{ID: "m-test", Text: "Test failed\nCOVE_TEST_FAILED dep"}}},
		&Thread{ID: "th-rev", Provider: ProviderCodex, Messages: []*Message{{ID: "m-rev", Text: "Review comment\nCOVE_REVISE dep"}}},
	)
	f.Steps[flowTest] = config.FlowStep{ThreadID: "th-test", Done: true}
	f.Steps[flowReview] = config.FlowStep{ThreadID: "th-rev", Done: true}

	gotFix := a.flowPrompt(f, flowFix)
	wantFix := strings.Join([]string{
		a.t("flow.instruction.fix"),
		role.Prompt + "\n" + a.t("team.previous") + "\n" + f.PreviousRound + "\n",
		f.Goal,
		f.Feedback,
		taskSummary(f),
		"go test ./...\nFAIL",
		f.RepairOwner,
		stepTitle(a, f, flowTest) + "\nTest failed\nCOVE_TEST_FAILED dep",
		stepTitle(a, f, flowReview) + "\nReview comment\nCOVE_REVISE dep",
	}, "\n\n")
	if gotFix != wantFix {
		t.Fatalf("small fix prompt changed:\n--- got ---\n%s\n--- want ---\n%s", gotFix, wantFix)
	}
}

func TestTruncateHeadTailEdgeCases(t *testing.T) {
	if got := truncateHeadTail("short", 10); got != "short" {
		t.Fatalf("short string altered: %q", got)
	}
	if got := truncateHeadTail("abcdef", 0); got != "" {
		t.Fatalf("maxLen=0 expected empty, got %q", got)
	}
	if got := truncateHeadTail("HEAD-middle-TAIL", 5); got != "-TAIL" || utf8.RuneCountInString(got) != 5 {
		t.Fatalf("tiny maxLen expected tail preservation, got %q", got)
	}
	cjk := "甲乙丙丁" + strings.Repeat("中", 100) + "戊己庚辛"
	got := truncateHeadTail(cjk, 30)
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 30 {
		t.Fatalf("invalid CJK head-tail truncation: valid=%v runes=%d got=%q", utf8.ValidString(got), utf8.RuneCountInString(got), got)
	}
	if !strings.HasPrefix(got, "甲乙丙丁") || !strings.HasSuffix(got, "戊己庚辛") {
		t.Fatalf("CJK head or tail lost: %q", got)
	}
}
