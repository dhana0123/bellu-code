# METADATA
# title: "Cloud Function accepts traffic from anywhere"
# custom:
#   id: iac.gcp.function-ingress-all
#   severity: medium
#   description: "Cloud Function accepts traffic from anywhere. The function is reachable from the internet."
#   resolution: "Set ingress_settings = ALLOW_INTERNAL_ONLY."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.gcp.function_ingress_all
import rego.v1

deny contains res if {
	input.type == "google_cloudfunctions_function"
	vals := [v |
		c1 := input.attributes["ingress_settings"]
		v := c1
		v != null
	]
	some v in vals
	v in {"ALLOW_ALL"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud Function accepts traffic from anywhere"])}
}
