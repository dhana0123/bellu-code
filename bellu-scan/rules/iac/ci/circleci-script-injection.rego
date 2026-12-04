# METADATA
# title: "CircleCI command interpolates a user-controlled value"
# custom:
#   id: iac.ci.circleci-script-injection
#   severity: high
#   description: "A run command contains `<< pipeline.git.branch >>`, `<< pipeline.git.tag >>` or a trigger parameter. CircleCI pastes the value into the command before the shell starts, so a crafted branch name can inject commands."
#   resolution: "Read the value from an environment variable such as `$CIRCLE_BRANCH` and quote it."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [circleci]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.circleci_script_injection
import rego.v1
deny contains res if {
	some s in input.ci_scripts
	regex.match(`<<\s*pipeline\.(git\.(branch|tag)|trigger_parameters\.[^>\s]*)\s*>>`, s.text)
	res := {
		"msg": "the command interpolates a user-controlled value",
		"path": s.at,
	}
}
