# METADATA
# title: "Cloud Function accepts traffic from anywhere"
# custom:
#   id: iac.gcp.function2-ingress-all
#   severity: medium
#   description: "Cloud Function accepts traffic from anywhere. The function is reachable from the internet."
#   resolution: "Set ingress_settings = ALLOW_INTERNAL_ONLY."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.function2_ingress_all
import rego.v1

deny contains res if {
	input.type == "google_cloudfunctions2_function"
	vals := [v |
		c1 := input.attributes["service_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["ingress_settings"]
		v := c3
		v != null
	]
	some v in vals
	v in {"ALLOW_ALL"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud Function accepts traffic from anywhere"])}
}
