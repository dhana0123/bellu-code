# METADATA
# title: "Filestore instance has no customer managed key"
# custom:
#   id: iac.gcp.filestore-no-cmek
#   severity: low
#   description: "Filestore instance has no customer managed key. Data uses a Google-managed key."
#   resolution: "Set kms_key_name."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.filestore_no_cmek
import rego.v1

deny contains res if {
	input.type == "google_filestore_instance"
	vals := [v |
		c1 := input.attributes["kms_key_name"]
		v := c1
		v != null
	]
	not input.unknown_keys["kms_key_name"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Filestore instance has no customer managed key"])}
}
