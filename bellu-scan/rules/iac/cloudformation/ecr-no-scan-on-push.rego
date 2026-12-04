# METADATA
# title: "ECR repository does not scan images on push"
# custom:
#   id: iac.cfn.ecr-no-scan-on-push
#   severity: medium
#   description: "ECR repository does not scan images on push. Known vulnerabilities in pushed images are not reported."
#   resolution: "Set ImageScanningConfiguration.ScanOnPush to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.cfn.ecr_no_scan_on_push
import rego.v1

deny contains res if {
	input.type == "AWS::ECR::Repository"
	vals := [v |
		c1 := input.attributes["ImageScanningConfiguration"]
		c2 := c1["ScanOnPush"]
		v := c2
		v != null
	]
	not input.unknown_keys["ImageScanningConfiguration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "ECR repository does not scan images on push"])}
}

deny contains res if {
	input.type == "AWS::ECR::Repository"
	vals := [v |
		c1 := input.attributes["ImageScanningConfiguration"]
		c2 := c1["ScanOnPush"]
		v := c2
		v != null
	]
	not input.unknown_keys["ImageScanningConfiguration"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "ECR repository does not scan images on push"])}
}
