# METADATA
# title: "Application Gateway allows TLS older than 1.2"
# custom:
#   id: iac.azure.appgw-old-tls
#   severity: medium
#   description: "Application Gateway allows TLS older than 1.2. Old protocol versions have known weaknesses."
#   resolution: "Set ssl_policy.min_protocol_version = TLSv1_2."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.azure.appgw_old_tls
import rego.v1

deny contains res if {
	input.type == "azurerm_application_gateway"
	vals := [v |
		c1 := input.attributes["ssl_policy"]
		is_array(c1)
		some e2 in c1
		c3 := e2["min_protocol_version"]
		v := c3
		v != null
	]
	some v in vals
	v in {"TLSv1_0", "TLSv1_1"}
	res := {"msg": sprintf("%s: %s", [input.address, "Application Gateway allows TLS older than 1.2"])}
}
