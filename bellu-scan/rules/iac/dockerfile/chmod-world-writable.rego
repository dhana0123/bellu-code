# METADATA
# title: "File mode is set to world-writable"
# custom:
#   id: iac.docker.chmod-world-writable
#   severity: medium
#   description: "File mode is set to world-writable. Any user in the container can change the file."
#   resolution: "Use the narrowest mode that works, such as 755 or 644."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.chmod_world_writable
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`chmod\s+(-[a-zA-Z]+\s+)*(0?777|a\+rwx|ugo\+rwx|o\+w)\b`, line)
	res := {
		"msg": "File mode is set to world-writable",
		"path": ["stages", si, "commands", ci],
	}
}
