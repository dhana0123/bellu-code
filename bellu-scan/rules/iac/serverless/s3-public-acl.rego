# METADATA
# title: "Serverless resources define a public S3 bucket"
# custom:
#   id: iac.sls.s3-public-acl
#   severity: high
#   description: "A bucket in the `resources` section has a public canned ACL (`PublicRead`, `PublicReadWrite` or `AuthenticatedRead`). Anyone can read the objects."
#   resolution: "Remove the `AccessControl` property, or set it to `Private`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [serverless]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.sls.s3_public_acl
import rego.v1

deny contains res if {
	some name, r in input.resources.Resources
	r.Type == "AWS::S3::Bucket"
	r.Properties.AccessControl in {"PublicRead", "PublicReadWrite", "AuthenticatedRead"}
	res := {
		"msg": sprintf("bucket %s has the ACL %s", [name, r.Properties.AccessControl]),
		"path": ["resources", "Resources", name, "Properties", "AccessControl"],
	}
}
