# METADATA
# title: "Defender plan uses the free tier"
# custom:
#   id: iac.azure.securitycenter-free-tier
#   severity: medium
#   description: "Defender plan uses the free tier. Threat protection is not active."
#   resolution: "Set tier = Standard."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.azure.securitycenter_free_tier
import rego.v1

deny contains res if {
	input.type == "azurerm_security_center_subscription_pricing"
	vals := [v |
		c1 := input.attributes["tier"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Free"}
	res := {"msg": sprintf("%s: %s", [input.address, "Defender plan uses the free tier"])}
}
