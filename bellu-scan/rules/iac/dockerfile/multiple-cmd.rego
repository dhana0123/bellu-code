# METADATA
# title: "Stage has more than one CMD"
# custom:
#   id: iac.docker.multiple-cmd
#   severity: low
#   description: "Stage has more than one CMD. Only the last CMD takes effect; earlier ones are dead and confusing."
#   resolution: "Keep one CMD per stage."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.multiple_cmd
import rego.v1

deny contains res if {
	some si, st in input.stages
	cmds := [i | some i, c in st.commands; c.cmd == "CMD"]
	count(cmds) > 1
	res := {"msg": "more than one CMD", "path": ["stages", si, "commands", cmds[1]]}
}
