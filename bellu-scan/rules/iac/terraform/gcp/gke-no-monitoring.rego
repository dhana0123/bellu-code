# METADATA
# title: "GKE monitoring is off"
# custom:
#   id: iac.gcp.gke-no-monitoring
#   severity: medium
#   description: "GKE monitoring is off. Cluster health is not collected."
#   resolution: "Do not set monitoring_service to none."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.gcp.gke_no_monitoring
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["monitoring_service"]
		v := c1
		v != null
	]
	some v in vals
	v in {"none"}
	res := {"msg": sprintf("%s: %s", [input.address, "GKE monitoring is off"])}
}
