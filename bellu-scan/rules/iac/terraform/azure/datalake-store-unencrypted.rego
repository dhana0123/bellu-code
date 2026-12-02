# METADATA
# title: "Data Lake Store encryption is disabled"
# custom:
#   id: iac.azure.datalake-store-unencrypted
#   severity: medium
#   description: "Data Lake Store encryption is disabled. Data at rest is not encrypted."
#   resolution: "Set encryption_state = Enabled."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.azure.datalake_store_unencrypted
import rego.v1

deny contains res if {
	input.type == "azurerm_data_lake_store"
	vals := [v |
		c1 := input.attributes["encryption_state"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Disabled"}
	res := {"msg": sprintf("%s: %s", [input.address, "Data Lake Store encryption is disabled"])}
}
