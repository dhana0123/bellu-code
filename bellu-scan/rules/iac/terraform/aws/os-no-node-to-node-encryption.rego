# METADATA
# title: "OpenSearch domain has no node-to-node encryption"
# custom:
#   id: iac.aws.os-no-node-to-node-encryption
#   severity: high
#   description: "OpenSearch domain has no node-to-node encryption. Cluster traffic can be read on the network."
#   resolution: "Set node_to_node_encryption.enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-13", "NIST-800-53:SC-28", "NIST-800-53:SC-8", "PCI-DSS:3.5", "PCI-DSS:4.2", "SOC2:CC6.1", "SOC2:CC6.7"]
package bellu.iac.aws.os_no_node_to_node_encryption
import rego.v1

deny contains res if {
	input.type == "aws_opensearch_domain"
	vals := [v |
		c1 := input.attributes["node_to_node_encryption"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["node_to_node_encryption"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "OpenSearch domain has no node-to-node encryption"])}
}

deny contains res if {
	input.type == "aws_opensearch_domain"
	vals := [v |
		c1 := input.attributes["node_to_node_encryption"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["node_to_node_encryption"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "OpenSearch domain has no node-to-node encryption"])}
}
