# METADATA
# title: "Bucket versioning is off"
# custom:
#   id: iac.gcp.storage-no-versioning
#   severity: low
#   description: "Bucket versioning is off. Overwritten objects cannot be recovered."
#   resolution: "Set versioning.enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.gcp.storage_no_versioning
import rego.v1

deny contains res if {
	input.type == "google_storage_bucket"
	vals := [v |
		c1 := input.attributes["versioning"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["versioning"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Bucket versioning is off"])}
}

deny contains res if {
	input.type == "google_storage_bucket"
	vals := [v |
		c1 := input.attributes["versioning"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["versioning"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Bucket versioning is off"])}
}
