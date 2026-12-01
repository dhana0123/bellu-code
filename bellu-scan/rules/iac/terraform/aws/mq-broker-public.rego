# METADATA
# title: "MQ broker is publicly accessible"
# custom:
#   id: iac.aws.mq-broker-public
#   severity: high
#   description: "MQ broker is publicly accessible. A public broker can be reached from the internet."
#   resolution: "Set publicly_accessible = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.mq_broker_public
import rego.v1

deny contains res if {
	input.type == "aws_mq_broker"
	vals := [v |
		c1 := input.attributes["publicly_accessible"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "MQ broker is publicly accessible"])}
}
