# METADATA
# title: "Composer environment is not private"
# custom:
#   id: iac.gcp.composer-public-environment
#   severity: medium
#   description: "Composer environment is not private. Workers get public IPs."
#   resolution: "Add private_environment_config."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.gcp.composer_public_environment
import rego.v1

deny contains res if {
	input.type == "google_composer_environment"
	vals := [v |
		c1 := input.attributes["config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["private_environment_config"]
		is_array(c3)
		some e4 in c3
		v := e4
		v != null
	]
	not input.unknown_keys["config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Composer environment is not private"])}
}
