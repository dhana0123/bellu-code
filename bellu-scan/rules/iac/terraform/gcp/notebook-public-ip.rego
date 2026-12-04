# METADATA
# title: "Notebook has a public IP"
# custom:
#   id: iac.gcp.notebook-public-ip
#   severity: medium
#   description: "Notebook has a public IP. The notebook is reachable from the internet."
#   resolution: "Set no_public_ip = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.gcp.notebook_public_ip
import rego.v1

deny contains res if {
	input.type == "google_notebooks_instance"
	vals := [v |
		c1 := input.attributes["no_public_ip"]
		v := c1
		v != null
	]
	not input.unknown_keys["no_public_ip"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Notebook has a public IP"])}
}

deny contains res if {
	input.type == "google_notebooks_instance"
	vals := [v |
		c1 := input.attributes["no_public_ip"]
		v := c1
		v != null
	]
	not input.unknown_keys["no_public_ip"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Notebook has a public IP"])}
}
