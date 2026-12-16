# METADATA
# title: "RDS instance disables automatic minor version upgrades"
# custom:
#   id: iac.cfn.rds-instance-minor-upgrades-off
#   severity: low
#   description: "RDS instance disables automatic minor version upgrades. Security patches are not applied automatically."
#   resolution: "Set AutoMinorVersionUpgrade to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.cfn.rds_instance_minor_upgrades_off
import rego.v1

deny contains res if {
	input.type == "AWS::RDS::DBInstance"
	vals := [v |
		c1 := input.attributes["AutoMinorVersionUpgrade"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance disables automatic minor version upgrades"])}
}
