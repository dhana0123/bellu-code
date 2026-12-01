# METADATA
# title: "Instance has vTPM off"
# custom:
#   id: iac.gcp.instance-no-vtpm
#   severity: low
#   description: "Instance has vTPM off. Boot integrity cannot be measured."
#   resolution: "Set shielded_instance_config.enable_vtpm = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.instance_no_vtpm
import rego.v1

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["shielded_instance_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enable_vtpm"]
		v := c3
		v != null
	]
	not input.unknown_keys["shielded_instance_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Instance has vTPM off"])}
}

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["shielded_instance_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enable_vtpm"]
		v := c3
		v != null
	]
	not input.unknown_keys["shielded_instance_config"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Instance has vTPM off"])}
}
