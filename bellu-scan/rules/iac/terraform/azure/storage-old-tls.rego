# METADATA
# title: "Storage account allows TLS older than 1.2"
# custom:
#   id: iac.azure.storage-old-tls
#   severity: medium
#   description: "Storage account allows TLS older than 1.2. Old protocol versions have known weaknesses."
#   resolution: "Set min_tls_version = TLS1_2."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.storage_old_tls
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["min_tls_version"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"TLS1_2"}
	res := {"msg": sprintf("%s: %s", [input.address, "Storage account allows TLS older than 1.2"])}
}
