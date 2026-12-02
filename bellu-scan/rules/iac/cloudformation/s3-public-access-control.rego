# METADATA
# title: "S3 bucket has a public canned ACL"
# custom:
#   id: iac.cfn.s3-public-access-control
#   severity: high
#   description: "S3 bucket has a public canned ACL. A public ACL exposes bucket objects to the internet."
#   resolution: "Set AccessControl to Private and grant access through policies."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.cfn.s3_public_access_control
import rego.v1

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["AccessControl"]
		v := c1
		v != null
	]
	some v in vals
	v in {"PublicRead", "PublicReadWrite", "AuthenticatedRead"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket has a public canned ACL"])}
}
