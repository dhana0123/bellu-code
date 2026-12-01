# METADATA
# title: "Security contact gets no alert notifications"
# custom:
#   id: iac.azure.securitycenter-no-alert-notifications
#   severity: low
#   description: "Security contact gets no alert notifications. Alerts may go unnoticed."
#   resolution: "Set alert_notifications = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.securitycenter_no_alert_notifications
import rego.v1

deny contains res if {
	input.type == "azurerm_security_center_contact"
	vals := [v |
		c1 := input.attributes["alert_notifications"]
		v := c1
		v != null
	]
	not input.unknown_keys["alert_notifications"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Security contact gets no alert notifications"])}
}

deny contains res if {
	input.type == "azurerm_security_center_contact"
	vals := [v |
		c1 := input.attributes["alert_notifications"]
		v := c1
		v != null
	]
	not input.unknown_keys["alert_notifications"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Security contact gets no alert notifications"])}
}
