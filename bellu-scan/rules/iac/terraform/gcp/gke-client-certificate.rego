# METADATA
# title: "GKE issues client certificates"
# custom:
#   id: iac.gcp.gke-client-certificate
#   severity: high
#   description: "GKE issues client certificates. Client certificates cannot be revoked."
#   resolution: "Set issue_client_certificate = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.gcp.gke_client_certificate
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["master_auth"]
		is_array(c1)
		some e2 in c1
		c3 := e2["client_certificate_config"]
		is_array(c3)
		some e4 in c3
		c5 := e4["issue_client_certificate"]
		v := c5
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "GKE issues client certificates"])}
}
