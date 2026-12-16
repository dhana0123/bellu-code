# METADATA
# title: "Network ACL entry allows ingress from any address"
# custom:
#   id: iac.cfn.nacl-entry-allows-any-ingress
#   severity: medium
#   description: "Network ACL entry allows ingress from any address. An allow entry for 0.0.0.0/0 removes the subnet-level filter."
#   resolution: "Restrict CidrBlock to known ranges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-5.1", "NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.cfn.nacl_entry_allows_any_ingress
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::NetworkAclEntry"
	input.attributes["RuleAction"] in {"allow"}
	input.attributes["Egress"] in {false}
	vals := [v |
		c1 := input.attributes["CidrBlock"]
		v := c1
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "Network ACL entry allows ingress from any address"])}
}
