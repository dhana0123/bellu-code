# METADATA
# title: "Knative container sets a secret in an environment variable"
# custom:
#   id: iac.knative.env-plain-secret
#   severity: high
#   description: "An environment variable that looks like a password, token or key has a literal `value`. The value is stored in version control and shows in the revision."
#   resolution: "Use `valueFrom.secretKeyRef` and keep the secret in a Kubernetes Secret."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [knative]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.knative.env_plain_secret
import rego.v1

deny contains res if {
	some c in input.knative_containers
	some j, e in object.get(c.container, "env", [])
	is_string(e.value)
	e.value != ""
	not startswith(e.value, "$")
	regex.match(`(?i)(password|passwd|secret|token|api[_-]?key|private[_-]?key|access[_-]?key)`, e.name)
	not regex.match(`(?i)(_file|_path|_url|_name|_id|_type|_count|_ttl)$`, e.name)
	res := {
		"msg": sprintf("environment variable %s has a literal value", [e.name]),
		"path": array.concat(c.at, ["env", j]),
	}
}
