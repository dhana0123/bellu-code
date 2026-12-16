package event

// Event_Stream message types. Each has a schema in the API contract.
const (
	TypeServerConnected   = "server.connected"
	TypeServerHeartbeat   = "server.heartbeat"
	TypeServerResync      = "server.resync"
	TypeConfigUpdated     = "config.updated"
	TypeConfigInvalid     = "config.invalid"
	TypeSessionCreated    = "session.created"
	TypeSessionUpdated    = "session.updated"
	TypeSessionDeleted    = "session.deleted"
	TypeSessionIdle       = "session.idle"
	TypeSessionError      = "session.error"
	TypeMessageUpdated    = "message.updated"
	TypeMessagePartUpdate = "message.part.updated"
	TypePermissionAsked   = "permission.requested"
	TypePermissionReplied = "permission.replied"
	TypeMCPStatus         = "mcp.status"
	TypeScanProgress      = "scan.progress"
	TypeJobUpdated        = "job.updated"
	TypeCodegraphBuild    = "codegraph.build"
	TypeBSKGStatus        = "bskg.status"
)

// AllTypes lists every event type in declaration order.
var AllTypes = []string{
	TypeServerConnected, TypeServerHeartbeat, TypeServerResync,
	TypeConfigUpdated, TypeConfigInvalid,
	TypeSessionCreated, TypeSessionUpdated, TypeSessionDeleted, TypeSessionIdle, TypeSessionError,
	TypeMessageUpdated, TypeMessagePartUpdate,
	TypePermissionAsked, TypePermissionReplied,
	TypeMCPStatus, TypeScanProgress, TypeJobUpdated, TypeCodegraphBuild, TypeBSKGStatus,
}
