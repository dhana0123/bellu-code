# METADATA
# title: "SQL threat detection keeps logs under 90 days"
# custom:
#   id: iac.azure.mssql-alert-short-retention
#   severity: low
#   description: "SQL threat detection keeps logs under 90 days. Short retention limits investigations."
#   resolution: "Set retention_days to 90 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.azure.mssql_alert_short_retention
import rego.v1

deny contains res if {
	input.type == "azurerm_mssql_server_security_alert_policy"
	vals := [v |
		c1 := input.attributes["retention_days"]
		v := c1
		v != null
	]
	some v in vals
	is_number(v)
	v < 90
	res := {"msg": sprintf("%s: %s", [input.address, "SQL threat detection keeps logs under 90 days"])}
}
