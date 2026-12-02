# METADATA
# title: "Instance has integrity monitoring off"
# custom:
#   id: iac.gcp.instance-no-integrity-monitoring
#   severity: low
#   description: "Instance has integrity monitoring off. Boot changes are not detected."
#   resolution: "Set shielded_instance_config.enable_integrity_monitoring = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:10.2", "PCI-DSS:2.2", "SOC2:CC7.1", "SOC2:CC7.2"]
package bellu.iac.gcp.instance_no_integrity_monitoring
import rego.v1

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["shielded_instance_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enable_integrity_monitoring"]
		v := c3
		v != null
	]
	not input.unknown_keys["shielded_instance_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Instance has integrity monitoring off"])}
}

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["shielded_instance_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enable_integrity_monitoring"]
		v := c3
		v != null
	]
	not input.unknown_keys["shielded_instance_config"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Instance has integrity monitoring off"])}
}
