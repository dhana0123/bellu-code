# METADATA
# title: "Storage blob versioning is off"
# custom:
#   id: iac.azure.storage-no-blob-versioning
#   severity: low
#   description: "Storage blob versioning is off. Overwritten blobs cannot be recovered."
#   resolution: "Set blob_properties.versioning_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.azure.storage_no_blob_versioning
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["blob_properties"]
		is_array(c1)
		some e2 in c1
		c3 := e2["versioning_enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["blob_properties"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Storage blob versioning is off"])}
}

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["blob_properties"]
		is_array(c1)
		some e2 in c1
		c3 := e2["versioning_enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["blob_properties"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Storage blob versioning is off"])}
}
