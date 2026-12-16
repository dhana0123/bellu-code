# METADATA
# title: "MSK cluster allows plaintext client traffic"
# custom:
#   id: iac.cfn.msk-plaintext-client-traffic
#   severity: high
#   description: "MSK cluster allows plaintext client traffic. Clients can send data to brokers without TLS."
#   resolution: "Set EncryptionInfo.EncryptionInTransit.ClientBroker to TLS."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.cfn.msk_plaintext_client_traffic
import rego.v1

deny contains res if {
	input.type == "AWS::MSK::Cluster"
	vals := [v |
		c1 := input.attributes["EncryptionInfo"]
		c2 := c1["EncryptionInTransit"]
		c3 := c2["ClientBroker"]
		v := c3
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"TLS"}
	res := {"msg": sprintf("%s: %s", [input.address, "MSK cluster allows plaintext client traffic"])}
}
