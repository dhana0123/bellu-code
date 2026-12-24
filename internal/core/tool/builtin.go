package tool

import (
	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/shell"
)

// Builtin holds what the default build-agent tools need.
type Builtin struct {
	Paths     *Paths
	Todos     *TodoStore
	Skills    SkillSource
	Subagents SubagentRunner
	// Questions answers the question tool. Nil makes every question call
	// fail with an error result.
	Questions QuestionAsker
	// Search runs the websearch tool. Nil makes every search call fail
	// with an error result.
	Search WebSearcher
	// Hooks fires shell.before for the shell tool; nil fires nothing.
	Hooks *hook.Runner
	// Shells keeps the background shell commands. Nil runs every shell
	// command in the foreground.
	Shells *shell.Registry
	// Worktrees runs the worktree tool. Nil keeps it off.
	Worktrees WorktreeHost
	// Codemode runs codemode programs. Nil keeps the codemode tool off.
	Codemode CodemodeRunner
	// Schedules runs the schedule tool. Nil keeps it off.
	Schedules ScheduleHost
	// Artifacts runs the artifact tool. Nil keeps it off.
	Artifacts ArtifactHost
	// Seek looks up known vulnerabilities for the seek tool. Nil keeps it off.
	Seek SeekRetriever
	// Security backs the findings, sbom and graph tools. Nil keeps them off.
	Security SecurityHost
}

// BuiltinNames are the default build-agent tool names in the order they are
// offered. It matches agent.DefaultTools.
var BuiltinNames = []string{
	"read", "list", "glob", "grep",
	"write", "edit", "patch",
	"shell", "webfetch", "websearch", "seek",
	"findings", "sbom", "graph",
	"todo", "question", "skill", "subagent", "worktree", "schedule", "artifact", "codemode",
}

// Builtins returns the default tool set of the build agent. A nil Todos
// store is replaced by a new one.
func Builtins(b Builtin) []Tool {
	todos := b.Todos
	if todos == nil {
		todos = NewTodoStore()
	}
	return []Tool{
		NewRead(b.Paths), NewList(b.Paths), NewGlob(b.Paths), NewGrep(b.Paths),
		NewWrite(b.Paths), NewEdit(b.Paths), NewPatch(b.Paths),
		&Shell{paths: b.Paths, Hooks: b.Hooks, Registry: b.Shells}, NewWebFetch(), NewWebSearch(b.Search), NewSeek(b.Seek),
		NewFindings(b.Security), NewSBOM(b.Security), NewGraph(b.Security),
		NewTodo(todos), NewQuestion(b.Questions), NewSkill(b.Skills), NewSubagent(b.Subagents),
		NewWorktree(b.Worktrees), NewSchedule(b.Schedules), NewArtifact(b.Artifacts), NewCodemode(b.Codemode),
	}
}
