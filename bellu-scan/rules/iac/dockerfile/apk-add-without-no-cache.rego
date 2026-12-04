# METADATA
# title: "apk add keeps the package index"
# custom:
#   id: iac.docker.apk-add-without-no-cache
#   severity: low
#   description: "apk add keeps the package index. The index stays in the layer and grows the image."
#   resolution: "Use apk add --no-cache."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.apk_add_without_no_cache
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`apk\s+(-[-a-z]+\s+)*add\b`, line)
	not regex.match(`--no-cache|/var/cache/apk`, line)
	res := {
		"msg": "apk add keeps the package index",
		"path": ["stages", si, "commands", ci],
	}
}
