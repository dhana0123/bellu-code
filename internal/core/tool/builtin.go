package tool

// Builtin holds what the default build-agent tools need.
type Builtin struct {
	Paths     *Paths
	Todos     *TodoStore
	Skills    SkillSource
	Subagents SubagentRunner
}

// BuiltinNames are the default build-agent tool names in the order they are
// offered. It matches agent.DefaultTools.
var BuiltinNames = []string{
	"read", "list", "glob", "grep",
	"write", "edit", "patch",
	"shell", "webfetch",
	"todo", "skill", "task",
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
		NewShell(b.Paths), NewWebFetch(),
		NewTodo(todos), NewSkill(b.Skills), NewTask(b.Subagents),
	}
}
