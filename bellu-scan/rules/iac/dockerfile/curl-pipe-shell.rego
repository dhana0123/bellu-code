# METADATA
# title: "Script is piped from the network into a shell"
# custom:
#   id: iac.docker.curl-pipe-shell
#   severity: high
#   description: "Script is piped from the network into a shell. The script is run without any integrity check."
#   resolution: "Download the file, verify its checksum, then run it."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.docker.curl_pipe_shell
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`(curl|wget)[^|;&]*\|\s*(sudo\s+)?(ba|z|da)?sh\b`, line)
	res := {
		"msg": "Script is piped from the network into a shell",
		"path": ["stages", si, "commands", ci],
	}
}
