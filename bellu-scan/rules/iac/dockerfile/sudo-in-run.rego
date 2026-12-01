# METADATA
# title: "RUN uses sudo"
# custom:
#   id: iac.docker.sudo-in-run
#   severity: medium
#   description: "RUN uses sudo. Build steps already run as the build user; sudo hides privilege changes."
#   resolution: "Switch user with USER instead of sudo."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.sudo_in_run
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`(^|[;&|(]\s*|\s)sudo\s`, line)
	res := {
		"msg": "RUN uses sudo",
		"path": ["stages", si, "commands", ci],
	}
}
