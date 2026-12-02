# METADATA
# title: "Storage account allows plain HTTP"
# custom:
#   id: iac.azure.storage-https-not-enforced
#   severity: high
#   description: "Storage account allows plain HTTP. Requests can be sent without TLS."
#   resolution: "Set https_traffic_only_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.azure.storage_https_not_enforced
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["https_traffic_only_enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "Storage account allows plain HTTP"])}
}
