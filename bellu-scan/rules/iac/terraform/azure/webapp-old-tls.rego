# METADATA
# title: "App allows TLS older than 1.2"
# custom:
#   id: iac.azure.webapp-old-tls
#   severity: medium
#   description: "App allows TLS older than 1.2. Old protocol versions have known weaknesses."
#   resolution: "Set site_config.minimum_tls_version = 1.2."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.azure.webapp_old_tls
import rego.v1

deny contains res if {
	input.type in {"azurerm_linux_web_app", "azurerm_windows_web_app", "azurerm_linux_function_app", "azurerm_windows_function_app"}
	vals := [v |
		c1 := input.attributes["site_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["minimum_tls_version"]
		v := c3
		v != null
	]
	some v in vals
	v in {"1.0", "1.1"}
	res := {"msg": sprintf("%s: %s", [input.address, "App allows TLS older than 1.2"])}
}
