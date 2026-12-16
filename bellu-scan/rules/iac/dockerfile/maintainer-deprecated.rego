# METADATA
# title: "MAINTAINER instruction is used"
# custom:
#   id: iac.docker.maintainer-deprecated
#   severity: info
#   description: "MAINTAINER instruction is used. MAINTAINER is deprecated."
#   resolution: "Use a LABEL org.opencontainers.image.authors instead."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.maintainer_deprecated
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "MAINTAINER"
	res := {"msg": "MAINTAINER is deprecated", "path": ["stages", si, "commands", ci]}
}
