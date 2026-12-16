# METADATA
# title: "DMS replication instance is public"
# custom:
#   id: iac.aws.dms-instance-public
#   severity: high
#   description: "DMS replication instance is public. A public instance can be reached from the internet."
#   resolution: "Set publicly_accessible = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.dms_instance_public
import rego.v1

deny contains res if {
	input.type == "aws_dms_replication_instance"
	vals := [v |
		c1 := input.attributes["publicly_accessible"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "DMS replication instance is public"])}
}
