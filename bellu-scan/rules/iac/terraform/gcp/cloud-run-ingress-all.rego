# METADATA
# title: "Cloud Run service accepts traffic from anywhere"
# custom:
#   id: iac.gcp.cloud-run-ingress-all
#   severity: low
#   description: "Cloud Run service accepts traffic from anywhere. The service is reachable from the internet."
#   resolution: "Set ingress = INGRESS_TRAFFIC_INTERNAL_ONLY."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.gcp.cloud_run_ingress_all
import rego.v1

deny contains res if {
	input.type == "google_cloud_run_v2_service"
	vals := [v |
		c1 := input.attributes["ingress"]
		v := c1
		v != null
	]
	some v in vals
	v in {"INGRESS_TRAFFIC_ALL"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud Run service accepts traffic from anywhere"])}
}
