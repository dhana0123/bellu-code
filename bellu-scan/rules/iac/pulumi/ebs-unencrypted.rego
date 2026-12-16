# METADATA
# title: "Pulumi EBS volume is not encrypted"
# custom:
#   id: iac.pulumi.ebs-unencrypted
#   severity: medium
#   description: "An AWS EBS volume sets `encrypted` to false. The data and the snapshots of the volume are stored unencrypted."
#   resolution: "Set `encrypted` to true and, if needed, a `kmsKeyId`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [pulumi]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.pulumi.ebs_unencrypted
import rego.v1

deny contains res if {
	some r in input.pulumi_resources
	r.provider == "aws"
	r.module == "ebs"
	r.kind == "volume"
	r.properties.encrypted == false
	res := {
		"msg": sprintf("volume %s is not encrypted", [r.name]),
		"path": array.concat(r.at, ["properties", "encrypted"]),
	}
}
