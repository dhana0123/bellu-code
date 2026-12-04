# METADATA
# title: "GKE has no workload identity"
# custom:
#   id: iac.gcp.gke-no-workload-identity
#   severity: medium
#   description: "GKE has no workload identity. Pods use node credentials."
#   resolution: "Add workload_identity_config."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.gcp.gke_no_workload_identity
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["workload_identity_config"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["workload_identity_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "GKE has no workload identity"])}
}
