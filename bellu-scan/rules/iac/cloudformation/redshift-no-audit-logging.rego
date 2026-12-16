# METADATA
# title: "Redshift cluster has no audit logging"
# custom:
#   id: iac.cfn.redshift-no-audit-logging
#   severity: low
#   description: "Redshift cluster has no audit logging. Connection and query activity is not recorded."
#   resolution: "Add LoggingProperties with a bucket name."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.cfn.redshift_no_audit_logging
import rego.v1

deny contains res if {
	input.type == "AWS::Redshift::Cluster"
	vals := [v |
		c1 := input.attributes["LoggingProperties"]
		v := c1
		v != null
	]
	not input.unknown_keys["LoggingProperties"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Redshift cluster has no audit logging"])}
}
