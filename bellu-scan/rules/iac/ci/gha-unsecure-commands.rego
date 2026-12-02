# METADATA
# title: "Deprecated unsecure workflow commands are enabled"
# custom:
#   id: iac.ci.gha-unsecure-commands
#   severity: high
#   description: "The workflow sets ACTIONS_ALLOW_UNSECURE_COMMANDS to true. That turns the set-env and add-path commands back on, and any log line that a user controls can then set environment variables."
#   resolution: "Remove the variable and use the GITHUB_ENV and GITHUB_PATH files instead."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SC-13", "NIST-800-53:SC-8", "NIST-800-53:SI-2", "PCI-DSS:4.2", "PCI-DSS:6.3", "SOC2:CC6.7", "SOC2:CC7.1"]
package bellu.iac.ci.gha_unsecure_commands
import rego.v1
deny contains res if {
	some v in input.ci_variables
	v.name == "ACTIONS_ALLOW_UNSECURE_COMMANDS"
	lower(v.value) == "true"
	res := {
		"msg": "ACTIONS_ALLOW_UNSECURE_COMMANDS is set to true",
		"path": v.at,
	}
}
