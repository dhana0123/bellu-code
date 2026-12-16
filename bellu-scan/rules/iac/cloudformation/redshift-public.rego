# METADATA
# title: "Redshift cluster is publicly accessible"
# custom:
#   id: iac.cfn.redshift-public
#   severity: critical
#   description: "Redshift cluster is publicly accessible. A public endpoint is reachable from the internet."
#   resolution: "Set PubliclyAccessible to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.cfn.redshift_public
import rego.v1

deny contains res if {
	input.type == "AWS::Redshift::Cluster"
	vals := [v |
		c1 := input.attributes["PubliclyAccessible"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Redshift cluster is publicly accessible"])}
}
