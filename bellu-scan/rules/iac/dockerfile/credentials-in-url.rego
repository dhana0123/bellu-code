# METADATA
# title: "A URL in RUN carries credentials"
# custom:
#   id: iac.docker.credentials-in-url
#   severity: high
#   description: "A URL in RUN carries credentials. The credentials stay in the image history."
#   resolution: "Use BuildKit secret mounts or a credential helper."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["CIS:DOCKER-4.10", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.docker.credentials_in_url
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`https?://[^/\s:@]+:[^/\s@]+@`, line)
	res := {
		"msg": "A URL in RUN carries credentials",
		"path": ["stages", si, "commands", ci],
	}
}
