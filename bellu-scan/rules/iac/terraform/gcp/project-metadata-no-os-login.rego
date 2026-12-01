# METADATA
# title: "Project metadata does not enable OS Login"
# custom:
#   id: iac.gcp.project-metadata-no-os-login
#   severity: medium
#   description: "Project metadata does not enable OS Login. SSH keys are not tied to IAM identities."
#   resolution: "Set enable-oslogin = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.project_metadata_no_os_login
import rego.v1

deny contains res if {
	input.type == "google_compute_project_metadata"
	vals := [v |
		c1 := input.attributes["metadata"]
		c2 := c1["enable-oslogin"]
		v := c2
		v != null
	]
	not input.unknown_keys["metadata"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Project metadata does not enable OS Login"])}
}

deny contains res if {
	input.type == "google_compute_project_metadata"
	vals := [v |
		c1 := input.attributes["metadata"]
		c2 := c1["enable-oslogin"]
		v := c2
		v != null
	]
	not input.unknown_keys["metadata"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Project metadata does not enable OS Login"])}
}
