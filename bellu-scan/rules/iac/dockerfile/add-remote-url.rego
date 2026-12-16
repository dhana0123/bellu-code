# METADATA
# title: "ADD downloads from a URL"
# custom:
#   id: iac.docker.add-remote-url
#   severity: medium
#   description: "ADD downloads from a URL. The download is not verified and is cached by URL."
#   resolution: "Download with curl or wget and verify a checksum, or COPY a local file."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.docker.add_remote_url
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "ADD"
	some src in c.value
	regex.match(`^https?://`, src)
	res := {"msg": "ADD downloads from a URL", "path": ["stages", si, "commands", ci]}
}
