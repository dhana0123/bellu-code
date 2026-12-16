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
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:AU-12", "NIST-800-53:AU-2", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:10.2", "SOC2:CC6.6", "SOC2:CC7.2"]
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
