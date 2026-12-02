# METADATA
# title: "SQL threat detection does not email admins"
# custom:
#   id: iac.azure.mssql-alert-no-admin-email
#   severity: low
#   description: "SQL threat detection does not email admins. Alerts may go unnoticed."
#   resolution: "Set email_account_admins = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.azure.mssql_alert_no_admin_email
import rego.v1

deny contains res if {
	input.type == "azurerm_mssql_server_security_alert_policy"
	vals := [v |
		c1 := input.attributes["email_account_admins"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "SQL threat detection does not email admins"])}
}
