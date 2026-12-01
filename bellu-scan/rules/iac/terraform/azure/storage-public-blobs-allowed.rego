# METADATA
# title: "Storage account allows public blob access"
# custom:
#   id: iac.azure.storage-public-blobs-allowed
#   severity: high
#   description: "Storage account allows public blob access. Containers can be made public."
#   resolution: "Set allow_nested_items_to_be_public = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.storage_public_blobs_allowed
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["allow_nested_items_to_be_public"]
		v := c1
		v != null
	]
	not input.unknown_keys["allow_nested_items_to_be_public"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Storage account allows public blob access"])}
}

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["allow_nested_items_to_be_public"]
		v := c1
		v != null
	]
	not input.unknown_keys["allow_nested_items_to_be_public"]
	some v in vals
	not v in {false, "false", "FALSE", "False"}
	res := {"msg": sprintf("%s: %s", [input.address, "Storage account allows public blob access"])}
}
