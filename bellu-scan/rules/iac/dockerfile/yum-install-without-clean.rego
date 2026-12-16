# METADATA
# title: "yum install keeps its cache"
# custom:
#   id: iac.docker.yum-install-without-clean
#   severity: low
#   description: "yum install keeps its cache. The cache stays in the layer and grows the image."
#   resolution: "Run yum clean all in the same RUN."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.yum_install_without_clean
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`(yum|dnf)\s+(-[-a-z]+\s+)*install\b`, line)
	not regex.match(`(yum|dnf)\s+clean\s+all`, line)
	res := {
		"msg": "yum install keeps its cache",
		"path": ["stages", si, "commands", ci],
	}
}
