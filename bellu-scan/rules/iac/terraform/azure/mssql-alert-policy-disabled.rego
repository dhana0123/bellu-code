# METADATA
# title: "SQL threat detection is disabled"
# custom:
#   id: iac.azure.mssql-alert-policy-disabled
#   severity: medium
#   description: "SQL threat detection is disabled. Anomalous activity is not reported."
#   resolution: "Set state = Enabled."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.mssql_alert_policy_disabled
import rego.v1

deny contains res if {
	input.type == "azurerm_mssql_server_security_alert_policy"
	vals := [v |
		c1 := input.attributes["state"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Disabled"}
	res := {"msg": sprintf("%s: %s", [input.address, "SQL threat detection is disabled"])}
}
