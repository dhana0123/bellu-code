# METADATA
# title: "SSL policy allows TLS older than 1.2"
# custom:
#   id: iac.gcp.ssl-policy-old-tls
#   severity: medium
#   description: "SSL policy allows TLS older than 1.2. Old protocol versions have known weaknesses."
#   resolution: "Set min_tls_version = TLS_1_2."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.gcp.ssl_policy_old_tls
import rego.v1

deny contains res if {
	input.type == "google_compute_ssl_policy"
	vals := [v |
		c1 := input.attributes["min_tls_version"]
		v := c1
		v != null
	]
	not input.unknown_keys["min_tls_version"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "SSL policy allows TLS older than 1.2"])}
}

deny contains res if {
	input.type == "google_compute_ssl_policy"
	vals := [v |
		c1 := input.attributes["min_tls_version"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"TLS_1_2"}
	res := {"msg": sprintf("%s: %s", [input.address, "SSL policy allows TLS older than 1.2"])}
}
