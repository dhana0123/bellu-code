# METADATA
# title: "RUN changes directory with cd"
# custom:
#   id: iac.docker.cd-instead-of-workdir
#   severity: low
#   description: "RUN changes directory with cd. The directory change is lost after the RUN and is hard to follow."
#   resolution: "Use WORKDIR."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.cd_instead_of_workdir
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`^\s*cd\s`, line)
	res := {
		"msg": "RUN changes directory with cd",
		"path": ["stages", si, "commands", ci],
	}
}
