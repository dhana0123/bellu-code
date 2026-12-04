# METADATA
# title: "Pulumi configuration holds a secret in plain text"
# custom:
#   id: iac.pulumi.config-plain-secret
#   severity: high
#   description: "A configuration key that looks like a password, token or key has a plain value in a Pulumi project or stack file. Pulumi stores secrets encrypted (`pulumi config set --secret`)."
#   resolution: "Set the value with `pulumi config set --secret`, so the file holds `secure: <ciphertext>`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [pulumi]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.pulumi.config_plain_secret
import rego.v1

deny contains res if {
	some c in input.pulumi_config
	not c.secure
	is_string(c.value)
	c.value != ""
	regex.match(`(?i)(password|passwd|secret|token|api[_-]?key|private[_-]?key|access[_-]?key)`, c.key)
	not regex.match(`(?i)(_file|_path|_url|_name|_id|_type|_count|_ttl)$`, c.key)
	res := {
		"msg": sprintf("configuration %s has a plain value", [c.key]),
		"path": c.at,
	}
}
