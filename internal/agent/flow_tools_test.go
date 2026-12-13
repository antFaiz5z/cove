package agent

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestFlowToolTransport(t *testing.T) {
	events := make(chan Event, 5)
	for _, mode := range []string{"worker", "split", "assist", "quality"} {
		req := RunRequest{Provider: ProviderClaude, Coordinator: mode == "split" || mode == "assist", FlowTools: mode}
		closeTools, err := req.openFlowTools(func(ev Event) { events <- ev })
		if err != nil {
			t.Fatal(err)
		}
		defer closeTools()
		call := func(method, params string) string {
			t.Helper()
			resp, err := http.Post(req.flowURL, "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil || !json.Valid(data) {
				t.Fatal(err, string(data))
			}
			return string(data)
		}
		if !strings.Contains(call("initialize", `{"protocolVersion":"2025-06-18"}`), "capabilities") {
			t.Fatal("handshake")
		}
		list := call("tools/list", "{}")
		for _, name := range []string{"report_progress", "request_help", "dispatch_tasks", "revise_plan", "submit_result"} {
			allowed := flowToolAllowed(mode, name)
			if name == "submit_result" && allowed != (mode == "quality") {
				t.Fatal(mode, name)
			}
			if strings.Contains(list, name) != allowed {
				t.Fatal(mode, list)
			}
			args := `{"message":"Example"}`
			if name == "dispatch_tasks" || name == "revise_plan" {
				args = `{"tasks":[{"id":"docs","role":"worker-1","title":"Write docs","depends_on":[]}]}`
			}
			if name == "submit_result" {
				args = `{"verdict":"needs_revision","summary":"Missing fixture","task_ids":["fixture"]}`
			}
			reply := call("tools/call", `{"name":"`+name+`","arguments":`+args+`}`)
			if !allowed {
				if len(events) != 0 || !strings.Contains(reply, "error") {
					t.Fatal("cross-role access", reply)
				}
				continue
			}
			select {
			case ev := <-events:
				if ev.Kind != EventFlowTool || ev.ToolID != name || ev.Text != args {
					t.Fatal(ev)
				}
			default:
				t.Fatal("no event", reply)
			}
		}
		for _, argv := range [][]string{buildClaudeStreamArgs(req), buildCodexAppServerArgs(req)} {
			if !strings.Contains(strings.Join(argv, " "), req.flowURL) {
				t.Fatal("missing per-turn server", argv)
			}
		}
		wire, _ := json.Marshal(req)
		if strings.Contains(string(wire), req.flowURL) {
			t.Fatal("live URL persisted")
		}
		closeTools()
		if resp, err := http.Get(req.flowURL); err == nil {
			resp.Body.Close()
			t.Fatal("closed tool still reachable")
		}
	}
}

func TestFlowToolScope(t *testing.T) {
	for _, req := range []RunRequest{{FlowTools: "worker", Coordinator: true}, {FlowTools: "split"}, {FlowTools: "assist"}, {FlowTools: "unexpected"}} {
		if closeTools, err := req.openFlowTools(func(Event) {}); err == nil {
			closeTools()
			t.Fatalf("invalid scope %+v", req)
		}
	}
	req := RunRequest{FlowTools: "worker", flowURL: "http://127.0.0.1:1/example"}
	var init acpInitialization
	req.addFlowACP(init)
	if len(req.MCPServers) != 0 {
		t.Fatal("unsupported transport")
	}
	if err := json.Unmarshal([]byte(`{"agentCapabilities":{"mcpCapabilities":{"http":true}}}`), &init); err != nil {
		t.Fatal(err)
	}
	req.addFlowACP(init)
	if len(req.MCPServers) != 1 || req.MCPServers[0]["url"] != req.flowURL {
		t.Fatal("ACP missing scoped server")
	}
	for _, raw := range []string{`{}`, `{"message":" "}`, `{"message":"Example","recipient":"other"}`} {
		if validFlowArguments("worker", json.RawMessage(raw)) {
			t.Fatal(raw)
		}
	}
}

func TestFlowResultValidation(t *testing.T) {
	for _, raw := range []string{
		`{"verdict":"passed","summary":"ok","task_ids":["x"]}`,
		`{"verdict":"passed","summary":" "}`,
		`{"verdict":"needs_revision","summary":"missing","task_ids":["x","x"]}`,
		`{"verdict":"unknown","summary":"ok"}`,
		`{"verdict":"passed","summary":"ok","auto_commit":true}`,
		`{"verdict":"blocked","verdict":"passed","summary":"ambiguous"}`,
		`{"verdict":"needs_revision","summary":"update","task_ids":null}`,
	} {
		if validFlowArguments("quality", json.RawMessage(raw)) {
			t.Errorf("accepted %s", raw)
		}
	}
}
