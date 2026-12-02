# METADATA
# title: "Default service accounts are kept with full roles"
# custom:
#   id: iac.gcp.default-service-accounts-kept
#   severity: medium
#   description: "Default service accounts are kept with full roles. Default accounts have the editor role."
#   resolution: "Set action = DELETE or DEPRIVILEGE."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC7.1"]
package bellu.iac.gcp.default_service_accounts_kept
import rego.v1

deny contains res if {
	input.type == "google_project_default_service_accounts"
	vals := [v |
		c1 := input.attributes["action"]
		v := c1
		v != null
	]
	some v in vals
	v in {"KEEP"}
	res := {"msg": sprintf("%s: %s", [input.address, "Default service accounts are kept with full roles"])}
}
