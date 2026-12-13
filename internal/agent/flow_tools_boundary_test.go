package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestFinishTaskMissingFieldsAndLengthBoundaries(t *testing.T) {
	exact1200 := strings.Repeat("测", 1200)
	over1200 := strings.Repeat("测", 1201)

	for _, tc := range []struct {
		name string
		raw  string
		want bool
	}{
		{"exact 1200 CJK runes", fmt.Sprintf(`{"summary":%q,"changed_files":[%q],"verification_notes":%q}`, exact1200, exact1200, exact1200), true},
		{"trimmed within 1200 runes", `{"summary":"  Sample summary  ","changed_files":["  a.go  "],"verification_notes":"  ok  "}`, true},
		{"summary 1200 runes plus space exceeds before trim", fmt.Sprintf(`{"summary":" %s","changed_files":[],"verification_notes":"ok"}`, exact1200), false},
		{"summary 1201 runes", fmt.Sprintf(`{"summary":%q,"changed_files":[],"verification_notes":"ok"}`, over1200), false},
		{"verification_notes 1201 runes", fmt.Sprintf(`{"summary":"ok","changed_files":[],"verification_notes":%q}`, over1200), false},
		{"changed_files entry 1201 runes", fmt.Sprintf(`{"summary":"ok","changed_files":[%q],"verification_notes":"ok"}`, over1200), false},
		{"missing summary", `{"changed_files":[],"verification_notes":"ok"}`, false},
		{"missing changed_files", `{"summary":"ok","verification_notes":"ok"}`, false},
		{"missing verification_notes", `{"summary":"ok","changed_files":[]}`, false},
		{"empty object", `{}`, false},
		{"non-object array", `[]`, false},
		{"non-object null", `null`, false},
		{"trailing garbage JSON", `{"summary":"ok","changed_files":[],"verification_notes":"ok"}{}`, false},
		{"duplicate changed_files key", `{"summary":"ok","changed_files":[],"changed_files":["a.go"],"verification_notes":"ok"}`, false},
		{"duplicate verification_notes key", `{"summary":"ok","changed_files":[],"verification_notes":"a","verification_notes":"b"}`, false},
		{"wrong summary type", `{"summary":123,"changed_files":[],"verification_notes":"ok"}`, false},
		{"wrong changed_files type", `{"summary":"ok","changed_files":"a.go","verification_notes":"ok"}`, false},
		{"wrong changed_files element type", `{"summary":"ok","changed_files":[123],"verification_notes":"ok"}`, false},
		{"wrong verification_notes type", `{"summary":"ok","changed_files":[],"verification_notes":true}`, false},
		{"blank changed_files entry", `{"summary":"ok","changed_files":["a.go"," \t "],"verification_notes":"ok"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			norm, ok := validFlowArguments("finish_task", json.RawMessage(tc.raw))
			if ok != tc.want {
				t.Fatalf("validFlowArguments=%v, want %v (raw=%.120s)", ok, tc.want, tc.raw)
			}
			if ok {
				res, parsed := ParseTaskResult(norm)
				if !parsed || res.Summary != strings.TrimSpace(res.Summary) || res.VerificationNotes != strings.TrimSpace(res.VerificationNotes) {
					t.Fatalf("unexpected normalized payload: %s", string(norm))
				}
			}
		})
	}

	// Verify HTTP MCP transport rejects invalid multi-field payloads with -32602 and emits no events.
	events := make(chan Event, 4)
	req := RunRequest{Provider: ProviderClaude, FlowTools: "worker"}
	closeTools, err := req.openFlowTools(func(ev Event) { events <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer closeTools()
	call := func(args string) string {
		t.Helper()
		resp, err := http.Post(req.flowURL, "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"finish_task","arguments":`+args+`}}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if reply := call(`{"summary":"ok","changed_files":[]}`); !strings.Contains(reply, "-32602") || len(events) != 0 {
		t.Fatalf("expected -32602 for missing verification_notes, got %s events=%d", reply, len(events))
	}
	if reply := call(fmt.Sprintf(`{"summary":%q,"changed_files":[" a.go ","a.go"],"verification_notes":"ok"}`, exact1200)); strings.Contains(reply, `"error"`) {
		t.Fatalf("expected boundary 1200-rune finish_task to pass, got %s", reply)
	}
	select {
	case ev := <-events:
		res, ok := ParseTaskResult([]byte(ev.Text))
		if !ok || !slices.Equal(res.ChangedFiles, []string{"a.go"}) {
			t.Fatalf("unexpected normalized event: %+v", ev)
		}
	default:
		t.Fatal("missing finish_task event on valid boundary call")
	}
}

func TestFinishTaskChangedFilesDedupAndLimit(t *testing.T) {
	makeFiles := func(items []string) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{
			"summary":            "Synthetic completion",
			"changed_files":      items,
			"verification_notes": "Synthetic verification",
		})
		return raw
	}

	twelveUnique := make([]string, 12)
	for i := range twelveUnique {
		twelveUnique[i] = fmt.Sprintf("pkg/file_%02d.go", i+1)
	}
	thirteenUnique := append(slices.Clone(twelveUnique), "pkg/file_13.go")
	thirteenDuplicate := make([]string, 13)
	for i := range thirteenDuplicate {
		thirteenDuplicate[i] = "pkg/dup.go"
	}
	twelveWithDups := []string{
		" a.go ", "b.go", "a.go", " c.go", "b.go ", "a.go",
		"c.go", "d.go", "a.go", "b.go", "d.go ", "e.go",
	}

	for _, tc := range []struct {
		name      string
		items     []string
		wantOK    bool
		wantFiles []string
	}{
		{"empty list", []string{}, true, []string{}},
		{"exact 12 unique", twelveUnique, true, twelveUnique},
		{"12 raw items deduplicated preserving order", twelveWithDups, true, []string{"a.go", "b.go", "c.go", "d.go", "e.go"}},
		{"13 unique rejected", thirteenUnique, false, nil},
		{"13 duplicates rejected before dedup", thirteenDuplicate, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			norm, ok := validFlowArguments("finish_task", makeFiles(tc.items))
			if ok != tc.wantOK {
				t.Fatalf("ok=%v, want %v", ok, tc.wantOK)
			}
			if !ok {
				return
			}
			res, parsed := ParseTaskResult(norm)
			if !parsed || !slices.Equal(res.ChangedFiles, tc.wantFiles) {
				t.Fatalf("changed_files=%v, want %v", res.ChangedFiles, tc.wantFiles)
			}
		})
	}
}

func TestSubmitResultAndSingleFieldToolBoundaries(t *testing.T) {
	exact12000 := strings.Repeat("评", 12000)
	over12000 := strings.Repeat("评", 12001)
	twelveIDs := make([]string, 12)
	for i := range twelveIDs {
		twelveIDs[i] = fmt.Sprintf("task-%02d", i+1)
	}
	twelveIDsJSON, _ := json.Marshal(twelveIDs)
	thirteenIDsJSON, _ := json.Marshal(append(slices.Clone(twelveIDs), "task-13"))

	for _, tc := range []struct {
		name string
		raw  string
		want bool
	}{
		{"passed with empty task_ids array", `{"verdict":"passed","summary":"ok","task_ids":[]}`, true},
		{"needs_revision with 12000 runes and surrounding space", fmt.Sprintf(`{"verdict":"needs_revision","summary":" %s ","task_ids":%s}`, exact12000, twelveIDsJSON), true},
		{"needs_revision without task_ids", `{"verdict":"needs_revision","summary":"general finding"}`, true},
		{"summary 12001 runes rejected", fmt.Sprintf(`{"verdict":"passed","summary":%q}`, over12000), false},
		{"missing verdict", `{"summary":"ok"}`, false},
		{"missing summary", `{"verdict":"passed"}`, false},
		{"13 task_ids rejected", fmt.Sprintf(`{"verdict":"needs_revision","summary":"too many","task_ids":%s}`, thirteenIDsJSON), false},
		{"whitespace-padded task_id rejected", `{"verdict":"needs_revision","summary":"bad id","task_ids":[" alpha "]}`, false},
		{"empty task_id rejected", `{"verdict":"needs_revision","summary":"empty id","task_ids":[""]}`, false},
		{"blocked with task_ids rejected", `{"verdict":"blocked","summary":"no env","task_ids":["alpha"]}`, false},
		{"failed with task_ids rejected", `{"verdict":"failed","summary":"crash","task_ids":["alpha"]}`, false},
		{"duplicate summary key rejected", `{"verdict":"passed","summary":"a","summary":"b"}`, false},
		{"duplicate task_ids key rejected", `{"verdict":"needs_revision","summary":"a","task_ids":["x"],"task_ids":["y"]}`, false},
		{"non-object rejected", `["passed","ok"]`, false},
	} {
		t.Run("submit_result/"+tc.name, func(t *testing.T) {
			if _, ok := validFlowArguments("submit_result", json.RawMessage(tc.raw)); ok != tc.want {
				t.Fatalf("validFlowArguments=%v, want %v", ok, tc.want)
			}
		})
	}

	exact1200 := strings.Repeat("进", 1200)
	over1200 := strings.Repeat("进", 1201)
	for _, name := range []string{"report_progress", "request_help"} {
		if _, ok := validFlowArguments(name, json.RawMessage(fmt.Sprintf(`{"message":%q}`, exact1200))); !ok {
			t.Errorf("%s rejected 1200 CJK runes", name)
		}
		if _, ok := validFlowArguments(name, json.RawMessage(fmt.Sprintf(`{"message":%q}`, over1200))); ok {
			t.Errorf("%s accepted 1201 CJK runes", name)
		}
	}

	makeTaskList := func(n int) json.RawMessage {
		items := make([]map[string]any, n)
		for i := range items {
			items[i] = map[string]any{"id": fmt.Sprintf("t%d", i+1), "title": "Synthetic", "role": "worker-1", "depends_on": []string{}}
		}
		raw, _ := json.Marshal(map[string]any{"tasks": items})
		return raw
	}
	for _, name := range []string{"dispatch_tasks", "revise_plan"} {
		if _, ok := validFlowArguments(name, makeTaskList(0)); ok {
			t.Errorf("%s accepted 0 tasks", name)
		}
		if _, ok := validFlowArguments(name, makeTaskList(12)); !ok {
			t.Errorf("%s rejected 12 tasks", name)
		}
		if _, ok := validFlowArguments(name, makeTaskList(13)); ok {
			t.Errorf("%s accepted 13 tasks", name)
		}
		if _, ok := validFlowArguments(name, json.RawMessage(`{"tasks":[{"id":"t1"}],"extra":true}`)); ok {
			t.Errorf("%s accepted extra top-level field", name)
		}
	}
}
