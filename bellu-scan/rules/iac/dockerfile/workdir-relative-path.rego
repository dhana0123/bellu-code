# METADATA
# title: "WORKDIR uses a relative path"
# custom:
#   id: iac.docker.workdir-relative-path
#   severity: low
#   description: "WORKDIR uses a relative path. The directory depends on earlier instructions and is easy to get wrong."
#   resolution: "Use an absolute path."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.workdir_relative_path
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "WORKDIR"
	p := c.value[0]
	not startswith(p, "/")
	not startswith(p, "$")
	not regex.match(`^[A-Za-z]:`, p)
	res := {"msg": "WORKDIR is relative", "path": ["stages", si, "commands", ci]}
}
