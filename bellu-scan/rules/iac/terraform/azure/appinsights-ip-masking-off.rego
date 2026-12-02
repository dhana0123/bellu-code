# METADATA
# title: "Application Insights stores client IP addresses"
# custom:
#   id: iac.azure.appinsights-ip-masking-off
#   severity: low
#   description: "Application Insights stores client IP addresses. Client IPs are personal data."
#   resolution: "Set disable_ip_masking = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.azure.appinsights_ip_masking_off
import rego.v1

deny contains res if {
	input.type == "azurerm_application_insights"
	vals := [v |
		c1 := input.attributes["disable_ip_masking"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Application Insights stores client IP addresses"])}
}
