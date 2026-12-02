# METADATA
# title: "Pulumi S3 bucket has a public ACL"
# custom:
#   id: iac.pulumi.s3-public-acl
#   severity: high
#   description: "An AWS S3 bucket or bucket ACL resource sets a public canned ACL (`public-read`, `public-read-write` or `authenticated-read`). Anyone, or any AWS user, can read the objects."
#   resolution: "Use the `private` ACL and grant access with bucket policies."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [pulumi]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.pulumi.s3_public_acl
import rego.v1

deny contains res if {
	some r in input.pulumi_resources
	r.provider == "aws"
	r.module == "s3"
	r.kind in {"bucket", "bucketv2", "bucketacl", "bucketaclv2"}
	r.properties.acl in {"public-read", "public-read-write", "authenticated-read"}
	res := {
		"msg": sprintf("resource %s has the ACL %s", [r.name, r.properties.acl]),
		"path": array.concat(r.at, ["properties", "acl"]),
	}
}
