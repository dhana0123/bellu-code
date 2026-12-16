# METADATA
# title: "SQL managed instance has a public endpoint"
# custom:
#   id: iac.azure.mssql-managed-instance-public-endpoint
#   severity: high
#   description: "SQL managed instance has a public endpoint. The instance is reachable from the internet."
#   resolution: "Set public_data_endpoint_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.azure.mssql_managed_instance_public_endpoint
import rego.v1

deny contains res if {
	input.type == "azurerm_mssql_managed_instance"
	vals := [v |
		c1 := input.attributes["public_data_endpoint_enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "SQL managed instance has a public endpoint"])}
}
