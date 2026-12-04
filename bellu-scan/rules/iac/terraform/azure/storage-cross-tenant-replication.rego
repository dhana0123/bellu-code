# METADATA
# title: "Storage account allows cross-tenant replication"
# custom:
#   id: iac.azure.storage-cross-tenant-replication
#   severity: low
#   description: "Storage account allows cross-tenant replication. Data can be copied to other tenants."
#   resolution: "Set cross_tenant_replication_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-6", "NIST-800-53:CP-10", "NIST-800-53:CP-9", "PCI-DSS:7.2", "SOC2:A1.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.azure.storage_cross_tenant_replication
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["cross_tenant_replication_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["cross_tenant_replication_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Storage account allows cross-tenant replication"])}
}

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["cross_tenant_replication_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["cross_tenant_replication_enabled"]
	some v in vals
	not v in {false, "false", "FALSE", "False"}
	res := {"msg": sprintf("%s: %s", [input.address, "Storage account allows cross-tenant replication"])}
}
