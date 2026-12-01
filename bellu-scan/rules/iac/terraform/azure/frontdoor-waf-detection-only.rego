# METADATA
# title: "Front Door WAF only detects"
# custom:
#   id: iac.azure.frontdoor-waf-detection-only
#   severity: low
#   description: "Front Door WAF only detects. Attacks are logged but not blocked."
#   resolution: "Set mode = Prevention."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.frontdoor_waf_detection_only
import rego.v1

deny contains res if {
	input.type == "azurerm_frontdoor_firewall_policy"
	vals := [v |
		c1 := input.attributes["mode"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Detection"}
	res := {"msg": sprintf("%s: %s", [input.address, "Front Door WAF only detects"])}
}
