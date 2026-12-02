# METADATA
# title: "Compose service turns off seccomp or AppArmor"
# custom:
#   id: iac.compose.security-opt-unconfined
#   severity: high
#   description: "A `security_opt` entry sets seccomp or AppArmor to `unconfined`. The container loses the default syscall and file access filter."
#   resolution: "Remove the entry, or point it at a custom profile that allows only what the service needs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [docker-compose]
package bellu.iac.compose.security_opt_unconfined
import rego.v1

deny contains res if {
	some name, svc in input.services
	some i, o in object.get(svc, "security_opt", [])
	is_string(o)
	regex.match(`^(seccomp|apparmor)[:=]unconfined$`, lower(o))
	res := {
		"msg": sprintf("service %s sets %s", [name, o]),
		"path": ["services", name, "security_opt", i],
	}
}
