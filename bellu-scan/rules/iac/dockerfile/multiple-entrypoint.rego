# METADATA
# title: "Stage has more than one ENTRYPOINT"
# custom:
#   id: iac.docker.multiple-entrypoint
#   severity: low
#   description: "Stage has more than one ENTRYPOINT. Only the last ENTRYPOINT takes effect; earlier ones are dead and confusing."
#   resolution: "Keep one ENTRYPOINT per stage."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.multiple_entrypoint
import rego.v1

deny contains res if {
	some si, st in input.stages
	cmds := [i | some i, c in st.commands; c.cmd == "ENTRYPOINT"]
	count(cmds) > 1
	res := {"msg": "more than one ENTRYPOINT", "path": ["stages", si, "commands", cmds[1]]}
}
