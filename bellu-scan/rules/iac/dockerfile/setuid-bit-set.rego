# METADATA
# title: "RUN sets the setuid bit"
# custom:
#   id: iac.docker.setuid-bit-set
#   severity: medium
#   description: "RUN sets the setuid bit. A setuid binary can raise privileges inside the container."
#   resolution: "Do not set setuid or setgid bits."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.docker.setuid_bit_set
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`chmod\s+(-[a-zA-Z]+\s+)*([ug]\+s|[2-7][0-7]{3})\b`, line)
	res := {
		"msg": "RUN sets the setuid bit",
		"path": ["stages", si, "commands", ci],
	}
}
