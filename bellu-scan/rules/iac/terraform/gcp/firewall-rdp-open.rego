# METADATA
# title: "Firewall allows RDP from the internet"
# custom:
#   id: iac.gcp.firewall-rdp-open
#   severity: high
#   description: "Firewall allows RDP from the internet. The management port is exposed to attackers."
#   resolution: "Limit source_ranges to trusted addresses."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.gcp.firewall_rdp_open
import rego.v1

open_source if "0.0.0.0/0" in input.attributes.source_ranges

open_source if "::/0" in input.attributes.source_ranges

ingress if object.get(input.attributes, "direction", "INGRESS") == "INGRESS"

port_open if {
	some a in input.attributes.allow
	a.protocol in {"tcp", "all"}
	some p in a.ports
	p == "3389"
}

port_open if {
	some a in input.attributes.allow
	a.protocol == "all"
}

port_open if {
	some a in input.attributes.allow
	a.protocol == "tcp"
	not a.ports
}

deny contains res if {
	input.type == "google_compute_firewall"
	ingress
	object.get(input.attributes, "disabled", false) != true
	open_source
	port_open
	res := {"msg": sprintf("%s: Firewall allows RDP from the internet", [input.address])}
}
