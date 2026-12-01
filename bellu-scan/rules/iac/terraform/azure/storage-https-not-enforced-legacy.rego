# METADATA
# title: "Storage account allows plain HTTP (provider 3 attribute)"
# custom:
#   id: iac.azure.storage-https-not-enforced-legacy
#   severity: high
#   description: "Storage account allows plain HTTP (provider 3 attribute). Requests can be sent without TLS."
#   resolution: "Set enable_https_traffic_only = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.storage_https_not_enforced_legacy
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["enable_https_traffic_only"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "Storage account allows plain HTTP (provider 3 attribute)"])}
}
