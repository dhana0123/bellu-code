# METADATA
# title: "Serverless environment variable holds a secret in plain text"
# custom:
#   id: iac.sls.env-plain-secret
#   severity: high
#   description: "An environment variable that looks like a password, token or key has a literal value in `serverless.yml`. The value is stored in version control and in the function configuration."
#   resolution: "Read the value at deploy time from Secrets Manager or SSM (`${ssm:/path~true}`), or fetch it in the function."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [serverless]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.sls.env_plain_secret
import rego.v1

env_vars contains {"name": k, "value": v, "path": ["provider", "environment", k]} if {
	some k, v in input.provider.environment
}

env_vars contains {"name": k, "value": v, "path": ["functions", name, "environment", k]} if {
	some name, fn in input.functions
	some k, v in fn.environment
}

deny contains res if {
	some e in env_vars
	is_string(e.value)
	e.value != ""
	not contains(e.value, "${")
	regex.match(`(?i)(password|passwd|secret|token|api[_-]?key|private[_-]?key|access[_-]?key)`, e.name)
	not regex.match(`(?i)(_file|_path|_url|_name|_id|_type|_count|_ttl)$`, e.name)
	res := {
		"msg": sprintf("environment variable %s has a literal value", [e.name]),
		"path": e.path,
	}
}
