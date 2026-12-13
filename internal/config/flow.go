package config

import (
	"encoding/json"
	"slices"
)

// AgentRole is copied into an orchestration so later edits to the library do
// not silently change the instructions or model of a running task.
type AgentRole struct {
	ID       string   `json:"id,omitempty"`
	Name     string   `json:"name,omitempty"`
	Provider string   `json:"provider"`
	Model    string   `json:"model,omitempty"`
	Effort   string   `json:"effort,omitempty"`
	Skills   []string `json:"skills,omitempty"`
	Prompt   string   `json:"prompt,omitempty"`
}

func (r AgentRole) Equal(other AgentRole) bool {
	return r.ID == other.ID && r.Name == other.Name && r.Provider == other.Provider &&
		r.Model == other.Model && r.Prompt == other.Prompt &&
		r.Effort == other.Effort && slices.Equal(r.Skills, other.Skills)
}

func (r AgentRole) Clone() AgentRole {
	r.Skills = slices.Clone(r.Skills)
	return r
}

// SavedTeam contains reusable assignments only. Project and execution state
// belong to each chat and workflow separately.
type SavedTeam struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Instructions string       `json:"instructions,omitempty"`
	Coordinator  AgentRole    `json:"coordinator"`
	Reviewer     AgentRole    `json:"reviewer"`
	Tester       *AgentRole   `json:"tester,omitempty"`
	Workers      []TeamWorker `json:"workers"`
}

// ChatTeam is the original assignment snapshot. A nil team means a single-agent
// session, including chats saved before team selection was available.
type ChatTeam struct {
	TeamName         string `json:"team_name,omitempty"`
	TeamInstructions string `json:"team_instructions,omitempty"`

	Tester  *AgentRole   `json:"tester,omitempty"`
	RepoID  string       `json:"repo_id"`
	Base    string       `json:"base"`
	Roles   [4]AgentRole `json:"roles"`
	Workers []TeamWorker `json:"workers,omitempty"`
}

type TeamWorker struct {
	ID   string    `json:"id"`
	Role AgentRole `json:"role"`
}

type TaskResult struct {
	Summary           string   `json:"summary"`
	ChangedFiles      []string `json:"changed_files"`
	VerificationNotes string   `json:"verification_notes"`
}

type FlowStep struct {
	WorkerBase   string      `json:"worker_base,omitempty"`
	WorkerDiff   string      `json:"worker_diff,omitempty"`
	CheckFailure string      `json:"check_failure,omitempty"`
	Result       *TaskResult `json:"result,omitempty"` // Immutable after successful turn completion.
	RerunRole    *AgentRole  `json:"rerun_role,omitempty"`
	Help         string      `json:"help,omitempty"`
	Guidance     string      `json:"guidance,omitempty"`

	ReportID string `json:"report_id,omitempty"`
	Hold     string `json:"hold,omitempty"`
	Problem  string `json:"problem,omitempty"`
	Skipped  bool   `json:"skipped,omitempty"`
	Backup   string `json:"backup,omitempty"`
	Previous string `json:"previous,omitempty"`
	ThreadID string `json:"thread_id,omitempty"`
	Running  bool   `json:"running,omitempty"`
	Done     bool   `json:"done,omitempty"`
}

type FlowTask struct {
	DiffStat     string    `json:"diff_stat,omitempty"`
	ScopePaths   []string  `json:"scope_paths,omitempty"`
	CheckCommand string    `json:"check_command,omitempty"`
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	DependsOn    []string  `json:"depends_on,omitempty"` // Read-only view. Use slices.Clone before modifying in place.
	Role         AgentRole `json:"role"`
	Step         FlowStep  `json:"step"`
	Integrated   bool      `json:"integrated,omitempty"`
}

type FlowEvent struct {
	At       int64  `json:"at"`
	State    string `json:"state"`
	Step     string `json:"step,omitempty"`
	Provider string `json:"provider,omitempty"`
}

const (
	AutonomyStrict        = "strict"
	AutonomyAutoIntegrate = "auto_integrate"
)

type Flow struct {
	IntegrationTask string   `json:"integration_task,omitempty"`
	Autonomy        string   `json:"autonomy,omitempty"`
	ToolPlan        string   `json:"tool_plan,omitempty"`
	Advice          string   `json:"advice,omitempty"`
	AdviceFor       []string `json:"advice_for,omitempty"` // Immutable worker IDs included in the current assistance prompt.

	TeamName         string `json:"team_name,omitempty"`
	TeamInstructions string `json:"team_instructions,omitempty"`

	ReviewedFiles *int         `json:"reviewed_files,omitempty"`
	Tester        *AgentRole   `json:"tester,omitempty"`
	PreviousRound string       `json:"previous_round,omitempty"`
	ContinueSHA   string       `json:"continue_sha,omitempty"`
	Workers       []TeamWorker `json:"workers,omitempty"`
	SourceMessage string       `json:"source_message,omitempty"`
	TokenBudget   int          `json:"token_budget,omitempty"`
	PastThreads   []string     `json:"past_threads,omitempty"`
	History       []FlowEvent  `json:"history,omitempty"`
	PausedFinding bool         `json:"paused_finding,omitempty"`
	CancelledFrom string       `json:"cancelled_from,omitempty"`
	Parallel      int          `json:"parallel,omitempty"`
	Fallback      string       `json:"fallback,omitempty"`
	PRHead        string       `json:"pr_head,omitempty"`
	PRNumber      int          `json:"pr_number,omitempty"`
	PRRepo        string       `json:"pr_repo,omitempty"`
	CheckCommands []string     `json:"check_commands,omitempty"` // Nonempty chains supersede the legacy single command.
	CheckCommand  string       `json:"check_command,omitempty"`
	CheckedSHA    string       `json:"checked_sha,omitempty"`
	Tasks         []FlowTask   `json:"tasks,omitempty"`
	RepairOwner   string       `json:"repair_owner,omitempty"`
	Repairs       int          `json:"repairs,omitempty"`
	ID            string       `json:"id"`
	RepoID        string       `json:"repo_id"`
	Base          string       `json:"base"`
	Goal          string       `json:"goal"`
	Source        string       `json:"source,omitempty"`
	Roles         [4]AgentRole `json:"roles"`
	Steps         [6]FlowStep  `json:"steps"`
	State         string       `json:"state"`
	Phase         string       `json:"phase,omitempty"`
	Error         string       `json:"error,omitempty"`
	Feedback      string       `json:"feedback,omitempty"`
	BaseSHA       string       `json:"base_sha,omitempty"`
	Reviewed      string       `json:"reviewed,omitempty"`
	Archived      bool         `json:"archived,omitempty"`
}

// Missing or unrecognized policies must never grant permission to commit.
func (f *Flow) UnmarshalJSON(data []byte) error {
	type plainFlow Flow
	next := plainFlow{Autonomy: AutonomyStrict}
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if next.Autonomy != AutonomyAutoIntegrate {
		next.Autonomy = AutonomyStrict
	}
	*f = Flow(next)
	return nil
}
