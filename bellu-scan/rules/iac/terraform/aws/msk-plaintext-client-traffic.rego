# METADATA
# title: "MSK cluster allows plaintext client traffic"
# custom:
#   id: iac.aws.msk-plaintext-client-traffic
#   severity: high
#   description: "MSK cluster allows plaintext client traffic. Messages can be read on the network."
#   resolution: "Set client_broker = TLS."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.msk_plaintext_client_traffic
import rego.v1

deny contains res if {
	input.type == "aws_msk_cluster"
	vals := [v |
		c1 := input.attributes["encryption_info"]
		is_array(c1)
		some e2 in c1
		c3 := e2["encryption_in_transit"]
		is_array(c3)
		some e4 in c3
		c5 := e4["client_broker"]
		v := c5
		v != null
	]
	some v in vals
	v in {"PLAINTEXT", "TLS_PLAINTEXT"}
	res := {"msg": sprintf("%s: %s", [input.address, "MSK cluster allows plaintext client traffic"])}
}
