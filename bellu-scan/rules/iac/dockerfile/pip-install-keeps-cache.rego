# METADATA
# title: "pip install keeps its cache"
# custom:
#   id: iac.docker.pip-install-keeps-cache
#   severity: low
#   description: "pip install keeps its cache. The cache stays in the layer and grows the image."
#   resolution: "Use pip install --no-cache-dir."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.pip_install_keeps_cache
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`pip3?\s+(-[-a-z]+\s+)*install\b`, line)
	not regex.match(`--no-cache-dir`, line)
	res := {
		"msg": "pip install keeps its cache",
		"path": ["stages", si, "commands", ci],
	}
}
