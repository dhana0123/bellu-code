# METADATA
# title: "MQ broker does not write general logs"
# custom:
#   id: iac.aws.mq-no-general-logs
#   severity: low
#   description: "MQ broker does not write general logs. Broker activity cannot be audited."
#   resolution: "Set logs.general = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.mq_no_general_logs
import rego.v1

deny contains res if {
	input.type == "aws_mq_broker"
	vals := [v |
		c1 := input.attributes["logs"]
		is_array(c1)
		some e2 in c1
		c3 := e2["general"]
		v := c3
		v != null
	]
	not input.unknown_keys["logs"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "MQ broker does not write general logs"])}
}

deny contains res if {
	input.type == "aws_mq_broker"
	vals := [v |
		c1 := input.attributes["logs"]
		is_array(c1)
		some e2 in c1
		c3 := e2["general"]
		v := c3
		v != null
	]
	not input.unknown_keys["logs"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "MQ broker does not write general logs"])}
}
