# METADATA
# title: "A private key file is copied into the image"
# custom:
#   id: iac.docker.copies-private-key
#   severity: high
#   description: "A private key file is copied into the image. Anyone with the image can read the key."
#   resolution: "Use BuildKit secret mounts or mount keys at run time."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["CIS:DOCKER-4.10", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.docker.copies_private_key
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd in {"COPY", "ADD"}
	some i, src in c.value
	i < count(c.value) - 1
	regex.match(`(^|/)(id_rsa|id_dsa|id_ecdsa|id_ed25519)$|\.(pem|key|p12|pfx)$`, src)
	res := {"msg": "a private key file is copied", "path": ["stages", si, "commands", ci]}
}
