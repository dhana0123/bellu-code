# METADATA
# title: "Storage container is public"
# custom:
#   id: iac.azure.storage-container-public
#   severity: high
#   description: "Storage container is public. Anyone can read the blobs."
#   resolution: "Set container_access_type = private."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.azure.storage_container_public
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_container"
	vals := [v |
		c1 := input.attributes["container_access_type"]
		v := c1
		v != null
	]
	some v in vals
	v in {"blob", "container"}
	res := {"msg": sprintf("%s: %s", [input.address, "Storage container is public"])}
}
