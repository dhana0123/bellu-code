# METADATA
# title: "Redshift cluster is publicly accessible"
# custom:
#   id: iac.aws.redshift-public
#   severity: high
#   description: "Redshift cluster is publicly accessible. A public warehouse can be reached from the internet."
#   resolution: "Set publicly_accessible = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.redshift_public
import rego.v1

deny contains res if {
	input.type == "aws_redshift_cluster"
	vals := [v |
		c1 := input.attributes["publicly_accessible"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Redshift cluster is publicly accessible"])}
}
