# METADATA
# title: "apt-get update runs alone in a layer"
# custom:
#   id: iac.docker.apt-update-without-install
#   severity: medium
#   description: "apt-get update runs alone in a layer. The cached index goes stale and later installs use old data."
#   resolution: "Run update and install in the same RUN."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.apt_update_without_install
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`apt(-get)?\s+update\b`, line)
	not regex.match(`\binstall\b`, line)
	res := {
		"msg": "apt-get update runs alone in a layer",
		"path": ["stages", si, "commands", ci],
	}
}
