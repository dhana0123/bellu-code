# METADATA
# title: "ADD is used for plain files"
# custom:
#   id: iac.docker.add-instead-of-copy
#   severity: low
#   description: "ADD is used for plain files. ADD has extra behavior (archives and URLs) that is easy to trigger by accident."
#   resolution: "Use COPY unless you need archive extraction."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["CIS:DOCKER-4.9", "NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.docker.add_instead_of_copy
import rego.v1

archive(src) if regex.match(`(?i)\.(tar|tgz|tar\.gz|tar\.bz2|tar\.xz|zip)$`, src)

remote(src) if regex.match(`^https?://`, src)

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "ADD"
	count(c.value) > 1
	some i, src in c.value
	i < count(c.value) - 1
	not archive(src)
	not remote(src)
	res := {"msg": "ADD used for a plain file", "path": ["stages", si, "commands", ci]}
}
