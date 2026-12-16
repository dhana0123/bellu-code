# METADATA
# title: "ENV sets a secret value"
# custom:
#   id: iac.docker.env-holds-secret
#   severity: high
#   description: "ENV sets a secret value. The value stays in the image layers and in docker inspect."
#   resolution: "Pass secrets at run time or use BuildKit secret mounts."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["CIS:DOCKER-4.10", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.docker.env_holds_secret
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "ENV"
	line := concat(" ", c.value)
	regex.match(`(?i)(^|\s)[a-z0-9_]*(password|passwd|secret|token|api_?key|private_?key)[a-z0-9_]*(=|\s+)[^$\s]\S*`, line)
	res := {
		"msg": "ENV sets a secret value",
		"path": ["stages", si, "commands", ci],
	}
}
