package event

// Event_Stream message types. Each has a schema in the API contract.
const (
	TypeServerConnected       = "server.connected"
	TypeServerHeartbeat       = "server.heartbeat"
	TypeServerResync          = "server.resync"
	TypeConfigUpdated         = "config.updated"
	TypeConfigInvalid         = "config.invalid"
	TypeSessionCreated        = "session.created"
	TypeSessionUpdated        = "session.updated"
	TypeSessionDeleted        = "session.deleted"
	TypeSessionIdle           = "session.idle"
	TypeSessionError          = "session.error"
	TypeSessionRetry          = "session.retry"
	TypeTurnStarted           = "turn.started"
	TypeSubagentStarted       = "subagent.background.started"
	TypeSubagentEnded         = "subagent.background.ended"
	TypeShellStarted          = "shell.started"
	TypeShellUpdated          = "shell.updated"
	TypeShellExited           = "shell.exited"
	TypeStepStarted           = "step.started"
	TypeStepEnded             = "step.ended"
	TypeTextDelta             = "text.delta"      // ephemeral
	TypeReasoningDelta        = "reasoning.delta" // ephemeral
	TypeToolInputStarted      = "tool.input.started"
	TypeToolInputDelta        = "tool.input.delta" // ephemeral
	TypeToolInputEnded        = "tool.input.ended"
	TypeToolOutputDelta       = "tool.output.delta" // ephemeral
	TypeMessageUpdated        = "message.updated"
	TypeMessagePartUpdate     = "message.part.updated"
	TypeMessageRemoved        = "message.removed"
	TypeSessionDiff           = "session.diff"
	TypeInboxAdded            = "inbox.added"
	TypeInboxChanged          = "inbox.changed"
	TypeInboxDelivered        = "inbox.delivered"
	TypeInboxRemoved          = "inbox.removed"
	TypeCompactionStarted     = "compaction.started"
	TypeCompactionEnded       = "compaction.ended"
	TypeCompactionFailed      = "compaction.failed"
	TypePermissionAsked       = "permission.requested"
	TypePermissionReplied     = "permission.replied"
	TypePermissionRuleSaved   = "permission.rule.saved"
	TypePermissionRuleRemoved = "permission.rule.removed"
	TypeQuestionAsked         = "question.asked"
	TypeQuestionReplied       = "question.replied"
	TypeMCPStatus             = "mcp.status"
	TypeScanProgress          = "scan.progress"
	TypeJobUpdated            = "job.updated"
	TypeCodegraphBuild        = "codegraph.build"
	TypeBSKGStatus            = "bskg.status"
	TypeScheduleUpdated       = "schedule.updated"
	TypeScheduleDeleted       = "schedule.deleted"
	TypeArtifactUpdated       = "artifact.updated"
	TypeArtifactDeleted       = "artifact.deleted"
	TypePluginStatus          = "plugin.status"
	TypeProjectUpdated        = "project.updated"
	TypeProjectDeleted        = "project.deleted"
	TypeFindingUpdated        = "finding.updated"
)

// AllTypes lists every event type in declaration order.
var AllTypes = []string{
	TypeServerConnected, TypeServerHeartbeat, TypeServerResync,
	TypeConfigUpdated, TypeConfigInvalid,
	TypeSessionCreated, TypeSessionUpdated, TypeSessionDeleted, TypeSessionIdle, TypeSessionError,
	TypeSessionRetry,
	TypeTurnStarted, TypeSubagentStarted, TypeSubagentEnded, TypeShellStarted, TypeShellUpdated, TypeShellExited, TypeStepStarted, TypeStepEnded, TypeTextDelta, TypeReasoningDelta,
	TypeToolInputStarted, TypeToolInputDelta, TypeToolInputEnded, TypeToolOutputDelta,
	TypeMessageUpdated, TypeMessagePartUpdate, TypeMessageRemoved, TypeSessionDiff,
	TypeInboxAdded, TypeInboxChanged, TypeInboxDelivered, TypeInboxRemoved,
	TypeCompactionStarted, TypeCompactionEnded, TypeCompactionFailed,
	TypePermissionAsked, TypePermissionReplied, TypePermissionRuleSaved, TypePermissionRuleRemoved,
	TypeQuestionAsked, TypeQuestionReplied,
	TypeMCPStatus, TypeScanProgress, TypeJobUpdated, TypeCodegraphBuild, TypeBSKGStatus,
	TypeScheduleUpdated, TypeScheduleDeleted, TypeArtifactUpdated, TypeArtifactDeleted, TypePluginStatus,
	TypeProjectUpdated, TypeProjectDeleted, TypeFindingUpdated,
}
