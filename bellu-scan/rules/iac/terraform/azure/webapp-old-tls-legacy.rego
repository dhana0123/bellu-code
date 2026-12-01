# METADATA
# title: "App service allows TLS older than 1.2"
# custom:
#   id: iac.azure.webapp-old-tls-legacy
#   severity: medium
#   description: "App service allows TLS older than 1.2. Old protocol versions have known weaknesses."
#   resolution: "Set site_config.min_tls_version = 1.2."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.webapp_old_tls_legacy
import rego.v1

deny contains res if {
	input.type == "azurerm_app_service"
	vals := [v |
		c1 := input.attributes["site_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["min_tls_version"]
		v := c3
		v != null
	]
	some v in vals
	v in {"1.0", "1.1"}
	res := {"msg": sprintf("%s: %s", [input.address, "App service allows TLS older than 1.2"])}
}
