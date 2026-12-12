package coveui

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"cove/internal/config"
)

// Keep the six original step positions stable for saved runs and direct launch.
// Planned worker sessions occupy the remaining positions.
const firstTask = len(flowSteps)

func stepAt(f *config.Flow, i int) *config.FlowStep {
	if i < firstTask {
		return &f.Steps[i]
	}
	return &f.Tasks[i-firstTask].Step
}

func workerID(f *config.Flow, i int) string {
	if i < firstTask {
		return flowSteps[i]
	}
	return f.Tasks[i-firstTask].ID
}

func workerIndexes(f *config.Flow) []int {
	if len(f.Tasks) == 0 {
		return []int{flowFront, flowBack}
	}
	var indexes []int
	for i := range f.Tasks {
		indexes = append(indexes, firstTask+i)
	}
	return indexes
}

func ownerIndex(f *config.Flow, id string) int {
	for _, i := range workerIndexes(f) {
		if workerID(f, i) == id {
			return i
		}
	}
	return -1
}

func stepRole(f *config.Flow, i int) config.AgentRole {
	role := *roleSlot(f, i)
	if backup := stepAt(f, i).Backup; backup != "" {
		role.Provider = backup
		role.Model = ""
	}
	return role
}

func roleSlot(f *config.Flow, i int) *config.AgentRole {
	if i == flowFix {
		if j := ownerIndex(f, f.RepairOwner); j >= 0 {
			i = j
		}
	}
	if i >= firstTask {
		return &f.Tasks[i-firstTask].Role
	}
	return &f.Roles[flowRoles[i]]
}

func stepTitle(a *App, f *config.Flow, i int) string {
	if i >= firstTask {
		return f.Tasks[i-firstTask].ID + " · " + f.Tasks[i-firstTask].Title
	}
	return a.t("flow." + flowSteps[i])
}

// A finished turn alone does not make its files available in a new checkout.
func readyWorkers(f *config.Flow) []int {
	var ready []int
	for _, i := range workerIndexes(f) {
		if i >= firstTask && f.Tasks[i-firstTask].Integrated {
			continue
		}
		if i >= firstTask && slices.ContainsFunc(f.Tasks[i-firstTask].DependsOn, func(dep string) bool {
			j := ownerIndex(f, dep)
			return j < firstTask || !f.Tasks[j-firstTask].Integrated
		}) {
			continue
		}
		ready = append(ready, i)
	}
	return ready
}

var taskID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,39}$`)

func (a *App) parseTasks(f *config.Flow, text string) ([]config.FlowTask, error) {
	invalid := errors.New(a.t("flow.invalidPlan"))
	var plan struct {
		Tasks []struct {
			ID, Title, Role string
			Depends         []string `json:"depends_on"`
		}
	}
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") && strings.HasSuffix(text, "```") {
		_, text, _ = strings.Cut(text, "\n")
		text = strings.TrimSuffix(text, "```")
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if !json.Valid([]byte(text)) || decoder.Decode(&plan) != nil || len(plan.Tasks) == 0 || len(plan.Tasks) > 12 {
		return nil, invalid
	}
	roles := map[string]config.AgentRole{"front": f.Roles[1], "back": f.Roles[2]}
	for _, r := range a.flow.roles {
		roles[r.ID] = r
	}
	var tasks []config.FlowTask
	for _, item := range plan.Tasks {
		role, ok := roles[item.Role]
		if !ok || len(item.Depends) > len(plan.Tasks) {
			return nil, invalid
		}

		tasks = append(tasks, config.FlowTask{ID: item.ID, Title: item.Title, DependsOn: item.Depends, Role: role})
	}
	if !validPlan(tasks) {
		return nil, invalid
	}
	return tasks, nil
}

func validPlan(tasks []config.FlowTask) bool {
	if len(tasks) == 0 || len(tasks) > 12 {
		return false
	}
	seen := map[string]bool{}
	for _, t := range tasks {
		if !taskID.MatchString(t.ID) || seen[t.ID] || strings.TrimSpace(t.Title) == "" {
			return false
		}
		seen[t.ID] = true
	}
	probe := config.Flow{Tasks: slices.Clone(tasks)}
	for remaining := len(tasks); remaining > 0; {
		wave := readyWorkers(&probe)
		if len(wave) == 0 {
			return false
		}
		for _, i := range wave {
			probe.Tasks[i-firstTask].Integrated = true
		}
		remaining -= len(wave)
	}
	return true
}

func (a *App) taskContract() string {
	names := map[string]string{"front": a.t("flow.front"), "back": a.t("flow.back")}
	for _, role := range a.flow.roles {
		names[role.ID] = role.Name
	}
	roles, _ := json.Marshal(names)
	return a.t("flow.instruction.split") + "\nrole = " + string(roles) + "\n" + `{"tasks":[{"id":"api","title":"...","role":"back","depends_on":[]},{"id":"ui","title":"...","role":"front","depends_on":["api"]}]}`
}

func taskSummary(f *config.Flow) string {
	var lines []string
	for _, i := range workerIndexes(f) {
		if stepAt(f, i).Skipped {
			continue
		}
		title := workerID(f, i)
		if i >= firstTask {
			title += " · " + f.Tasks[i-firstTask].Title
		}
		lines = append(lines, title)
	}
	return strings.Join(lines, "\n")
}

func (a *App) finishQuality(f *config.Flow, i int, text string) {
	fail := "COVE_REVISE"
	if i == flowTest {
		fail = "COVE_TEST_FAILED"
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	last := strings.Fields(lines[len(lines)-1])
	// Require one unambiguous verdict on the last line. A truncated reply cannot pass.
	for _, line := range lines[:len(lines)-1] {
		if strings.Contains(line, "COVE_PASS") || strings.Contains(line, "COVE_REVISE") || strings.Contains(line, "COVE_TEST_FAILED") {
			last = nil
			break
		}
	}
	if len(last) == 1 && last[0] == "COVE_PASS" {
		f.Steps[i].Done = true
		if i == flowTest {
			a.startFlow(f, "review")
		} else {
			f.State = "accept"
			a.flowChanged()
		}
		return
	}
	if len(last) > 0 && len(last) <= 2 && last[0] == fail {
		owner := ""
		if len(last) == 2 {
			owner = last[1]
		} else if len(f.Tasks) == 1 {
			owner = f.Tasks[0].ID
		}
		a.requestRepair(f, owner)
		return
	}
	a.flowFailure(f, errors.New(a.t("flow.invalidVerdict")))
}

func (a *App) requestRepair(f *config.Flow, owner string) {
	if owner != f.RepairOwner {
		// Even two roles backed by the same model must not resume each other's session.
		f.Steps[flowFix] = config.FlowStep{}
	}
	f.RepairOwner = owner
	f.State = "revise"
	if ownerIndex(f, owner) >= 0 && f.Repairs < 2 {
		f.Repairs++
		a.startFlow(f, "fix")
		return
	}
	a.flowChanged()
}

func stepSlug(f *config.Flow, i int) string {
	if i >= firstTask {
		return fmt.Sprintf("%s-job-%d", f.ID, i-firstTask+1)
	}
	return f.ID + "-" + flowSteps[i]
}
