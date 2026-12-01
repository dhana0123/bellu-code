# METADATA
# title: "Firewall rule has no logging"
# custom:
#   id: iac.gcp.firewall-no-logging
#   severity: low
#   description: "Firewall rule has no logging. Allowed or denied traffic cannot be reviewed."
#   resolution: "Add log_config."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.firewall_no_logging
import rego.v1

deny contains res if {
	input.type == "google_compute_firewall"
	vals := [v |
		c1 := input.attributes["log_config"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["log_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Firewall rule has no logging"])}
}
