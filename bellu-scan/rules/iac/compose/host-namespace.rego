# METADATA
# title: "Compose service shares a host namespace"
# custom:
#   id: iac.compose.host-namespace
#   severity: high
#   description: "A service sets `pid`, `ipc`, `uts` or `userns_mode` to `host`. The container then sees the processes, memory or user IDs of the host."
#   resolution: "Remove the setting so the container gets its own namespace."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [docker-compose]
package bellu.iac.compose.host_namespace
import rego.v1

deny contains res if {
	some name, svc in input.services
	some key in ["pid", "ipc", "uts", "userns_mode"]
	svc[key] == "host"
	res := {
		"msg": sprintf("service %s sets %s to host", [name, key]),
		"path": ["services", name, key],
	}
}
