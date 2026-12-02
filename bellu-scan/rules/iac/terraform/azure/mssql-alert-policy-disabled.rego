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
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:10.2", "PCI-DSS:2.2", "SOC2:CC7.1", "SOC2:CC7.2"]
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
