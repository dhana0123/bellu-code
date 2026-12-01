# METADATA
# title: "Dataproc nodes have public IPs"
# custom:
#   id: iac.gcp.dataproc-public-ip
#   severity: medium
#   description: "Dataproc nodes have public IPs. Nodes are reachable from the internet."
#   resolution: "Set internal_ip_only = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.dataproc_public_ip
import rego.v1

deny contains res if {
	input.type == "google_dataproc_cluster"
	vals := [v |
		c1 := input.attributes["cluster_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["gce_cluster_config"]
		is_array(c3)
		some e4 in c3
		c5 := e4["internal_ip_only"]
		v := c5
		v != null
	]
	not input.unknown_keys["cluster_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Dataproc nodes have public IPs"])}
}

deny contains res if {
	input.type == "google_dataproc_cluster"
	vals := [v |
		c1 := input.attributes["cluster_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["gce_cluster_config"]
		is_array(c3)
		some e4 in c3
		c5 := e4["internal_ip_only"]
		v := c5
		v != null
	]
	not input.unknown_keys["cluster_config"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Dataproc nodes have public IPs"])}
}
