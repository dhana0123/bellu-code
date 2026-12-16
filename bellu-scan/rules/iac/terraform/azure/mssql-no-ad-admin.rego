# METADATA
# title: "SQL server has no Azure AD administrator"
# custom:
#   id: iac.azure.mssql-no-ad-admin
#   severity: low
#   description: "SQL server has no Azure AD administrator. Password-only administration is harder to audit."
#   resolution: "Add azuread_administrator."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.azure.mssql_no_ad_admin
import rego.v1

deny contains res if {
	input.type == "azurerm_mssql_server"
	vals := [v |
		c1 := input.attributes["azuread_administrator"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["azuread_administrator"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "SQL server has no Azure AD administrator"])}
}
