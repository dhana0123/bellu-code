# METADATA
# title: "App does not require client certificates"
# custom:
#   id: iac.azure.webapp-no-client-cert
#   severity: low
#   description: "App does not require client certificates. Clients are not authenticated by certificate."
#   resolution: "Set client_certificate_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.azure.webapp_no_client_cert
import rego.v1

deny contains res if {
	input.type in {"azurerm_linux_web_app", "azurerm_windows_web_app"}
	vals := [v |
		c1 := input.attributes["client_certificate_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["client_certificate_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "App does not require client certificates"])}
}

deny contains res if {
	input.type in {"azurerm_linux_web_app", "azurerm_windows_web_app"}
	vals := [v |
		c1 := input.attributes["client_certificate_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["client_certificate_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "App does not require client certificates"])}
}
