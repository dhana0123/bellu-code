# METADATA
# title: "Storage blob soft delete is off"
# custom:
#   id: iac.azure.storage-no-blob-soft-delete
#   severity: low
#   description: "Storage blob soft delete is off. Deleted blobs cannot be recovered."
#   resolution: "Add blob_properties.delete_retention_policy."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.azure.storage_no_blob_soft_delete
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["blob_properties"]
		is_array(c1)
		some e2 in c1
		c3 := e2["delete_retention_policy"]
		is_array(c3)
		some e4 in c3
		v := e4
		v != null
	]
	not input.unknown_keys["blob_properties"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Storage blob soft delete is off"])}
}
