# METADATA
# title: "Redshift enhanced VPC routing is off"
# custom:
#   id: iac.aws.redshift-no-enhanced-vpc-routing
#   severity: low
#   description: "Redshift enhanced VPC routing is off. COPY and UNLOAD traffic leaves the VPC."
#   resolution: "Set enhanced_vpc_routing = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.aws.redshift_no_enhanced_vpc_routing
import rego.v1

deny contains res if {
	input.type == "aws_redshift_cluster"
	vals := [v |
		c1 := input.attributes["enhanced_vpc_routing"]
		v := c1
		v != null
	]
	not input.unknown_keys["enhanced_vpc_routing"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Redshift enhanced VPC routing is off"])}
}

deny contains res if {
	input.type == "aws_redshift_cluster"
	vals := [v |
		c1 := input.attributes["enhanced_vpc_routing"]
		v := c1
		v != null
	]
	not input.unknown_keys["enhanced_vpc_routing"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Redshift enhanced VPC routing is off"])}
}
