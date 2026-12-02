# METADATA
# title: "GKE legacy ABAC is on"
# custom:
#   id: iac.gcp.gke-legacy-abac
#   severity: high
#   description: "GKE legacy ABAC is on. Legacy authorization grants broad access."
#   resolution: "Set enable_legacy_abac = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.gcp.gke_legacy_abac
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["enable_legacy_abac"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "GKE legacy ABAC is on"])}
}
