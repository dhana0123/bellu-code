# METADATA
# title: "GKE cluster has no resource labels"
# custom:
#   id: iac.gcp.gke-no-labels
#   severity: low
#   description: "GKE cluster has no resource labels. Ownership and cost cannot be traced."
#   resolution: "Set resource_labels."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.gke_no_labels
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["resource_labels"]
		v := c1
		v != null
	]
	not input.unknown_keys["resource_labels"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "GKE cluster has no resource labels"])}
}
