# METADATA
# title: "Instance uses the default service account"
# custom:
#   id: iac.gcp.instance-default-service-account
#   severity: medium
#   description: "Instance uses the default service account. The default account has the editor role."
#   resolution: "Set service_account.email."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.instance_default_service_account
import rego.v1

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["service_account"]
		is_array(c1)
		some e2 in c1
		c3 := e2["email"]
		v := c3
		v != null
	]
	not input.unknown_keys["service_account"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Instance uses the default service account"])}
}
