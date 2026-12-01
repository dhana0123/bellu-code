# METADATA
# title: "HTTPS proxy has no SSL policy"
# custom:
#   id: iac.gcp.https-proxy-no-ssl-policy
#   severity: medium
#   description: "HTTPS proxy has no SSL policy. The default policy allows old TLS versions."
#   resolution: "Set ssl_policy."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.https_proxy_no_ssl_policy
import rego.v1

deny contains res if {
	input.type == "google_compute_target_https_proxy"
	vals := [v |
		c1 := input.attributes["ssl_policy"]
		v := c1
		v != null
	]
	not input.unknown_keys["ssl_policy"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "HTTPS proxy has no SSL policy"])}
}
