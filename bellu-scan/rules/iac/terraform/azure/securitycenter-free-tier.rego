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
