# METADATA
# title: "Compose service sets a secret in an environment variable"
# custom:
#   id: iac.compose.env-plain-secret
#   severity: high
#   description: "An environment variable that looks like a password, token or key has a literal value in the compose file. The value is stored in version control and shows in `docker inspect`."
#   resolution: "Read the value from a Docker secret or from an environment variable of the host (`${NAME}`), and keep the file outside the repository."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [docker-compose]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.compose.env_plain_secret
import rego.v1

deny contains res if {
	some e in input.compose_env
	is_string(e.value)
	e.value != ""
	not startswith(e.value, "$")
	not lower(e.value) in {"true", "false", "yes", "no", "0", "1"}
	regex.match(`(?i)(password|passwd|secret|token|api[_-]?key|private[_-]?key|access[_-]?key)`, e.name)
	not regex.match(`(?i)(_file|_path|_url|_name|_id|_type|_count|_ttl)$`, e.name)
	res := {
		"msg": sprintf("service %s sets %s to a literal value", [e.service, e.name]),
		"path": e.at,
	}
}
