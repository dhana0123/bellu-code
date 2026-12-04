# METADATA
# title: "Security alerts do not reach subscription admins"
# custom:
#   id: iac.azure.securitycenter-no-admin-alerts
#   severity: low
#   description: "Security alerts do not reach subscription admins. Alerts may go unnoticed."
#   resolution: "Set alerts_to_admins = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.azure.securitycenter_no_admin_alerts
import rego.v1

deny contains res if {
	input.type == "azurerm_security_center_contact"
	vals := [v |
		c1 := input.attributes["alerts_to_admins"]
		v := c1
		v != null
	]
	not input.unknown_keys["alerts_to_admins"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Security alerts do not reach subscription admins"])}
}

deny contains res if {
	input.type == "azurerm_security_center_contact"
	vals := [v |
		c1 := input.attributes["alerts_to_admins"]
		v := c1
		v != null
	]
	not input.unknown_keys["alerts_to_admins"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Security alerts do not reach subscription admins"])}
}
