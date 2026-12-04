# METADATA
# title: "DNS zone signs with RSASHA1"
# custom:
#   id: iac.gcp.dns-dnssec-rsasha1
#   severity: medium
#   description: "DNS zone signs with RSASHA1. RSASHA1 is deprecated."
#   resolution: "Use rsasha256 or stronger."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.gcp.dns_dnssec_rsasha1
import rego.v1

deny contains res if {
	input.type == "google_dns_managed_zone"
	vals := [v |
		c1 := input.attributes["dnssec_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["default_key_specs"]
		is_array(c3)
		some e4 in c3
		c5 := e4["algorithm"]
		v := c5
		v != null
	]
	some v in vals
	v in {"rsasha1"}
	res := {"msg": sprintf("%s: %s", [input.address, "DNS zone signs with RSASHA1"])}
}
