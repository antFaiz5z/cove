package agent

import (
	"bytes"
	"crypto/rand"
	"slices"
	"unicode/utf8"

	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"cove/internal/config"
)

// An endpoint belongs to exactly one CLI turn. Neither a caller-supplied
// thread ID nor ordinary assistant text can select a recipient.
func flowToolAllowed(mode, name string) bool {
	switch mode {
	case "split":
		return name == "dispatch_tasks"
	case "quality":
		return name == "submit_result"
	case "worker":
		return name == "report_progress" || name == "request_help" || name == "finish_task"
	case "assist":
		return name == "revise_plan"
	}
	return false
}

func flowToolList(mode string) []map[string]any {
	if mode == "quality" {
		return []map[string]any{flowResultTool()}
	}
	var tools []map[string]any
	for _, item := range []struct{ name, description string }{
		{"dispatch_tasks", "Submit a complete assignment graph to Cove for human approval. Never starts workers directly."},
		{"revise_plan", "Propose new or changed unstarted tasks for human approval. Omitted tasks stay unchanged. Dependencies may refer to existing tasks."},
		{"report_progress", "Report a concise milestone for your own task. Continue working."},
		{"request_help", "Report a blocker to the coordinator. Stop this turn without claiming completion."},
	} {
		if !flowToolAllowed(mode, item.name) {
			continue
		}
		key := "message"
		value := map[string]any{"type": "string", "minLength": 1, "maxLength": 1200}
		if mode != "worker" {
			key = "tasks"
			text := map[string]string{"type": "string"}
			task := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"id", "title", "role", "depends_on"}, "properties": map[string]any{
				"id": text, "title": text, "details": text, "role": text, "scope_paths": map[string]any{"type": "array", "items": text}, "depends_on": map[string]any{"type": "array", "items": text},
			}}
			value = map[string]any{"type": "array", "minItems": 1, "maxItems": 12, "items": task}
		}
		tools = append(tools, map[string]any{"name": item.name, "description": item.description, "inputSchema": map[string]any{"type": "object", "additionalProperties": false, "required": []string{key}, "properties": map[string]any{key: value}}})
	}
	if mode == "worker" {
		text := map[string]any{"type": "string", "minLength": 1, "maxLength": 1200}
		tools = append(tools, map[string]any{
			"name": "finish_task", "description": "Confirm completion with a summary, changed files and verification notes. Never submit while blocked.",
			"inputSchema": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"summary", "changed_files", "verification_notes"},
				"properties": map[string]any{"summary": text, "verification_notes": text, "changed_files": map[string]any{"type": "array", "maxItems": 12, "items": text}}},
		})
	}
	return tools
}

func (req *RunRequest) openFlowTools(emit func(Event)) (func(), error) {
	mode := req.FlowTools
	if mode == "" {
		return func() {}, nil
	}
	if len(flowToolList(mode)) == 0 || req.Coordinator != (mode == "split" || mode == "assist") {
		return nil, fmt.Errorf("invalid orchestration tool scope")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	host := listener.Addr().String()
	path := "/" + rand.Text()
	req.flowURL = "http://" + host + path
	// Stateless streamable HTTP. The bearer path is generated inside the
	// runner, after the request was persisted for background recovery.
	var mu sync.Mutex
	calls := 0
	server := &http.Server{ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16384}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.URL.Path != path || r.Header.Get("Origin") != "" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var rpc struct {
			JSONRPC string
			ID      json.RawMessage
			Method  string
			Params  struct {
				Name, ProtocolVersion string
				Arguments             json.RawMessage
			}
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil || json.Unmarshal(body, &rpc) != nil || rpc.JSONRPC != "2.0" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(rpc.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		response := map[string]any{"jsonrpc": "2.0", "id": rpc.ID}
		fail := func(code int, msg string) { response["error"] = map[string]any{"code": code, "message": msg} }
		switch rpc.Method {
		case "initialize":
			version := rpc.Params.ProtocolVersion
			switch version {
			case "2025-03-26", "2025-06-18", "2025-11-25":
			default:
				version = "2025-06-18"
			}
			response["result"] = map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": struct{}{}}, "serverInfo": map[string]string{"name": "cove_flow", "version": "1"}}
		case "ping":
			response["result"] = struct{}{}
		case "resources/list":
			response["result"] = map[string]any{"resources": []any{}}
		case "resources/templates/list":
			response["result"] = map[string]any{"resourceTemplates": []any{}}
		case "tools/list":
			response["result"] = map[string]any{"tools": flowToolList(mode)}
		case "tools/call":
			name, args := rpc.Params.Name, rpc.Params.Arguments
			if !flowToolAllowed(mode, name) {
				fail(-32602, "Tool is unavailable for this turn")
				break
			}
			args, ok := validFlowArguments(name, args)
			if !ok {
				fail(-32602, "Invalid tool arguments")
				break
			}
			mu.Lock()
			if calls >= 32 {
				fail(-32602, "Turn limit reached")
			} else {
				calls++
				emit(Event{Kind: EventFlowTool, ToolID: name, Text: string(args)})
				response["result"] = map[string]any{"content": []map[string]string{{"type": "text", "text": "Submitted to Cove for validation. No execution or approval granted."}}}
			}
			mu.Unlock()
		default:
			fail(-32601, "Method not found")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	})
	go func() { _ = server.Serve(listener) }()
	return func() { _ = server.Close() }, nil
}

func validFlowArguments(name string, args json.RawMessage) (json.RawMessage, bool) {
	switch name {
	case "submit_result":
		_, ok := ParseFlowResult(args)
		return args, ok
	case "finish_task":
		result, ok := ParseTaskResult(args)
		if !ok {
			return nil, false
		}
		normalized, err := json.Marshal(result)
		return normalized, err == nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(args, &fields) != nil || len(fields) != 1 {
		return nil, false
	}
	switch name {
	case "report_progress", "request_help":
		var msg string
		return args, json.Unmarshal(fields["message"], &msg) == nil && validTaskText(msg)
	case "dispatch_tasks", "revise_plan":
		var tasks []json.RawMessage
		return args, json.Unmarshal(fields["tasks"], &tasks) == nil && len(tasks) > 0 && len(tasks) <= 12
	}
	return nil, false
}

func validTaskText(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 1200
}

func ParseTaskResult(raw []byte) (*config.TaskResult, bool) {
	// Decode exactly three distinct fields. A map alone would hide duplicate keys.
	var r config.TaskResult
	fields := map[string]any{"summary": &r.Summary, "changed_files": &r.ChangedFiles, "verification_notes": &r.VerificationNotes}
	d := json.NewDecoder(bytes.NewReader(raw))
	if start, _ := d.Token(); start != json.Delim('{') || !json.Valid(raw) {
		return nil, false
	}
	for d.More() {
		key, _ := d.Token()
		name := key.(string)
		if fields[name] == nil || d.Decode(fields[name]) != nil {
			return nil, false
		}
		delete(fields, name)
	}
	if !validTaskText(r.Summary) || !validTaskText(r.VerificationNotes) || r.ChangedFiles == nil || len(r.ChangedFiles) > 12 {
		return nil, false
	}
	r.Summary = strings.TrimSpace(r.Summary)
	r.VerificationNotes = strings.TrimSpace(r.VerificationNotes)
	files := r.ChangedFiles[:0]
	for _, file := range r.ChangedFiles {
		if !validTaskText(file) {
			return nil, false
		}
		file = strings.TrimSpace(file)
		if !slices.Contains(files, file) {
			files = append(files, file)
		}
	}
	r.ChangedFiles = files
	return &r, true
}

func (req RunRequest) claudeFlowTools() []string {
	var names []string
	if req.flowURL != "" {
		for _, tool := range flowToolList(req.FlowTools) {
			names = append(names, "mcp__cove_flow__"+tool["name"].(string))
		}
	}
	return names
}

func (req *RunRequest) addFlowACP(init acpInitialization) {
	if req.flowURL != "" && init.AgentCapabilities.MCP.HTTP {
		req.MCPServers = append(req.MCPServers, map[string]any{"type": "http", "name": "cove_flow", "url": req.flowURL, "headers": []any{}})
	}
}
