# METADATA
# title: "NSG allows all ports from the internet"
# custom:
#   id: iac.azure.nsg-all-ports-open
#   severity: high
#   description: "NSG allows all ports from the internet. Every service on the subnet is exposed."
#   resolution: "Limit the source and the ports."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.nsg_all_ports_open
import rego.v1

open_source(r) if r.source_address_prefix in {"*", "0.0.0.0/0", "Internet", "any", "<nw>/0"}

open_source(r) if {
	some s in r.source_address_prefixes
	s in {"*", "0.0.0.0/0", "Internet", "any", "<nw>/0"}
}

open_port(r) if {
	r.destination_port_range == "*"
}

open_port(r) if {
	"*" in {x | some x in r.destination_port_ranges}
}

deny contains res if {
	input.type == "azurerm_network_security_rule"
	r := input.attributes
	r.direction == "Inbound"
	r.access == "Allow"
	open_source(r)
	open_port(r)
	res := {"msg": sprintf("%s: NSG allows all ports from the internet", [input.address])}
}

deny contains res if {
	input.type == "azurerm_network_security_group"
	some r in input.attributes.security_rule
	r.direction == "Inbound"
	r.access == "Allow"
	open_source(r)
	open_port(r)
	res := {"msg": sprintf("%s: NSG allows all ports from the internet", [input.address])}
}
