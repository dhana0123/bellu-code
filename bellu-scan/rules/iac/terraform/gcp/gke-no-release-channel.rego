# METADATA
# title: "GKE has no release channel"
# custom:
#   id: iac.gcp.gke-no-release-channel
#   severity: low
#   description: "GKE has no release channel. Upgrades are not managed."
#   resolution: "Add release_channel."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.gcp.gke_no_release_channel
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["release_channel"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["release_channel"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "GKE has no release channel"])}
}
