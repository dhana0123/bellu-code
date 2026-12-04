# METADATA
# title: "GKE application-layer secrets encryption is off"
# custom:
#   id: iac.gcp.gke-secrets-not-encrypted
#   severity: medium
#   description: "GKE application-layer secrets encryption is off. Secrets in etcd use only the default encryption."
#   resolution: "Set database_encryption.state = ENCRYPTED."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.gcp.gke_secrets_not_encrypted
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["database_encryption"]
		is_array(c1)
		some e2 in c1
		c3 := e2["state"]
		v := c3
		v != null
	]
	not input.unknown_keys["database_encryption"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "GKE application-layer secrets encryption is off"])}
}

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["database_encryption"]
		is_array(c1)
		some e2 in c1
		c3 := e2["state"]
		v := c3
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"ENCRYPTED"}
	res := {"msg": sprintf("%s: %s", [input.address, "GKE application-layer secrets encryption is off"])}
}
