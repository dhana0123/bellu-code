# METADATA
# title: "Compose service adds a dangerous Linux capability"
# custom:
#   id: iac.compose.cap-add-dangerous
#   severity: high
#   description: "A service adds ALL, SYS_ADMIN, SYS_MODULE, SYS_PTRACE, NET_ADMIN or DAC_READ_SEARCH. These capabilities let a process in the container change the kernel, the network or other processes."
#   resolution: "Drop the capability, or add a narrower one, for example `NET_BIND_SERVICE`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [docker-compose]
package bellu.iac.compose.cap_add_dangerous
import rego.v1

deny contains res if {
	some name, svc in input.services
	some i, c in object.get(svc, "cap_add", [])
	is_string(c)
	regex.match(`^(CAP_)?(ALL|SYS_ADMIN|SYS_MODULE|SYS_PTRACE|NET_ADMIN|DAC_READ_SEARCH)$`, upper(c))
	res := {
		"msg": sprintf("service %s adds the capability %s", [name, c]),
		"path": ["services", name, "cap_add", i],
	}
}
