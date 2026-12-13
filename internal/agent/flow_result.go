package agent

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

// FlowResult describes evidence for the current turn only. The scheduler owns
// the phase, task roster, checkout and every authorization.
type FlowResult struct {
	Verdict string   `json:"verdict"`
	Summary string   `json:"summary"`
	TaskIDs []string `json:"task_ids,omitempty"`
}

var flowVerdicts = []string{"passed", "needs_revision", "blocked", "failed"}

func flowResultTool() map[string]any {
	return map[string]any{
		"name":        "submit_result",
		"description": "Submit the final result once. Include evidence in summary. Use needs_revision for actionable findings and task_ids only for the responsible tasks. Use blocked if unable to check, failed for an execution error.",
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"verdict", "summary"},
			"properties": map[string]any{
				"verdict":  map[string]any{"type": "string", "enum": flowVerdicts},
				"summary":  map[string]any{"type": "string", "minLength": 1, "maxLength": 12000},
				"task_ids": map[string]any{"type": "array", "maxItems": 12, "uniqueItems": true, "items": map[string]any{"type": "string", "minLength": 1}},
			},
		},
	}
}

func ParseFlowResult(raw []byte) (FlowResult, bool) {
	var r FlowResult
	// Unmarshal alone silently accepts duplicate keys, allowing a later
	// "passed" to replace a conflicting finding in the very same submission.
	if !json.Valid(raw) {
		return r, false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if start, _ := d.Token(); start != json.Delim('{') {
		return r, false
	}
	seen := map[string]bool{}
	for d.More() {
		key, _ := d.Token()
		name := key.(string)
		if seen[name] {
			return FlowResult{}, false
		}
		seen[name] = true
		var dest any
		switch name {
		case "verdict":
			dest = &r.Verdict
		case "summary":
			dest = &r.Summary
		case "task_ids":
			dest = &r.TaskIDs
		default:
			return FlowResult{}, false
		}
		if d.Decode(dest) != nil {
			return FlowResult{}, false
		}
	}
	if !slices.Contains(flowVerdicts, r.Verdict) || seen["task_ids"] && r.TaskIDs == nil {
		return FlowResult{}, false
	}
	r.Summary = strings.TrimSpace(r.Summary)
	if r.Summary == "" || utf8.RuneCountInString(r.Summary) > 12000 || len(r.TaskIDs) > 12 || len(r.TaskIDs) != 0 && r.Verdict != "needs_revision" {
		return FlowResult{}, false
	}
	for i, id := range r.TaskIDs {
		if id == "" || strings.TrimSpace(id) != id || slices.Contains(r.TaskIDs[:i], id) {
			return FlowResult{}, false
		}
	}
	return r, true
}
