# METADATA
# title: "Bucket has no access logging"
# custom:
#   id: iac.gcp.storage-no-access-logs
#   severity: low
#   description: "Bucket has no access logging. Requests cannot be audited."
#   resolution: "Add a logging block."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.gcp.storage_no_access_logs
import rego.v1

deny contains res if {
	input.type == "google_storage_bucket"
	vals := [v |
		c1 := input.attributes["logging"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["logging"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Bucket has no access logging"])}
}
