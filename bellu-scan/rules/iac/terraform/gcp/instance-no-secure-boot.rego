# METADATA
# title: "Instance has Secure Boot off"
# custom:
#   id: iac.gcp.instance-no-secure-boot
#   severity: low
#   description: "Instance has Secure Boot off. Boot-level malware is not blocked."
#   resolution: "Set shielded_instance_config.enable_secure_boot = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:2.2", "PCI-DSS:4.2", "SOC2:CC6.7", "SOC2:CC7.1"]
package bellu.iac.gcp.instance_no_secure_boot
import rego.v1

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["shielded_instance_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enable_secure_boot"]
		v := c3
		v != null
	]
	not input.unknown_keys["shielded_instance_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Instance has Secure Boot off"])}
}

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["shielded_instance_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enable_secure_boot"]
		v := c3
		v != null
	]
	not input.unknown_keys["shielded_instance_config"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Instance has Secure Boot off"])}
}
