# METADATA
# title: "DNS zone has DNSSEC off"
# custom:
#   id: iac.gcp.dns-dnssec-off
#   severity: medium
#   description: "DNS zone has DNSSEC off. Responses can be forged."
#   resolution: "Set dnssec_config.state = on."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.gcp.dns_dnssec_off
import rego.v1

deny contains res if {
	input.type == "google_dns_managed_zone"
	vals := [v |
		c1 := input.attributes["dnssec_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["state"]
		v := c3
		v != null
	]
	some v in vals
	v in {"off"}
	res := {"msg": sprintf("%s: %s", [input.address, "DNS zone has DNSSEC off"])}
}
