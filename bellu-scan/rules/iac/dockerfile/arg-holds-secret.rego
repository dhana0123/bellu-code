# METADATA
# title: "ARG carries a secret"
# custom:
#   id: iac.docker.arg-holds-secret
#   severity: medium
#   description: "ARG carries a secret. Build arguments are stored in the image history."
#   resolution: "Use BuildKit secret mounts."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["CIS:DOCKER-4.10", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.docker.arg_holds_secret
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "ARG"
	line := concat(" ", c.value)
	regex.match(`(?i)^[a-z0-9_]*(password|passwd|secret|token|api_?key|private_?key)[a-z0-9_]*(=.*)?$`, line)
	res := {
		"msg": "ARG carries a secret",
		"path": ["stages", si, "commands", ci],
	}
}
