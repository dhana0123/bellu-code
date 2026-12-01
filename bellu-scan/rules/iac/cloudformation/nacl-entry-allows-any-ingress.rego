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
