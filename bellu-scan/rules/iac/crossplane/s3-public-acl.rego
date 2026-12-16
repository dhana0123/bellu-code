# METADATA
# title: "Crossplane S3 bucket has a public ACL"
# custom:
#   id: iac.crossplane.s3-public-acl
#   severity: high
#   description: "An AWS S3 bucket or bucket ACL managed resource sets a public canned ACL (`public-read`, `public-read-write` or `authenticated-read`)."
#   resolution: "Use the `private` ACL and grant access with bucket policies."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [crossplane]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.crossplane.s3_public_acl
import rego.v1

deny contains res if {
	some r in input.crossplane_resources
	r.provider == "aws"
	r.service == "s3"
	r.kind in {"Bucket", "BucketACL"}
	r.for_provider.acl in {"public-read", "public-read-write", "authenticated-read"}
	res := {
		"msg": sprintf("%s %s has the ACL %s", [r.kind, r.name, r.for_provider.acl]),
		"path": array.concat(r.at, ["acl"]),
	}
}
