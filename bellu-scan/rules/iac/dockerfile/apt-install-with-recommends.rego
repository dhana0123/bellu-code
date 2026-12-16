# METADATA
# title: "apt-get install pulls in recommended packages"
# custom:
#   id: iac.docker.apt-install-with-recommends
#   severity: low
#   description: "apt-get install pulls in recommended packages. Extra packages grow the image and the attack surface."
#   resolution: "Use apt-get install --no-install-recommends."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.apt_install_with_recommends
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`apt(-get)?\s+(-[-a-z]+\s+)*install\b`, line)
	not regex.match(`--no-install-recommends`, line)
	res := {
		"msg": "apt-get install pulls in recommended packages",
		"path": ["stages", si, "commands", ci],
	}
}
