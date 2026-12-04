# METADATA
# title: "GKE is not VPC-native"
# custom:
#   id: iac.gcp.gke-no-ip-alias
#   severity: low
#   description: "GKE is not VPC-native. Pod IPs are not routable and not covered by VPC controls."
#   resolution: "Add ip_allocation_policy."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.gcp.gke_no_ip_alias
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["ip_allocation_policy"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["ip_allocation_policy"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "GKE is not VPC-native"])}
}
