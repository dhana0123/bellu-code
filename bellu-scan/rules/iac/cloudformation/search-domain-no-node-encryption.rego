# METADATA
# title: "Search domain has no node-to-node encryption"
# custom:
#   id: iac.cfn.search-domain-no-node-encryption
#   severity: high
#   description: "Search domain has no node-to-node encryption. Cluster traffic can be read on the network."
#   resolution: "Set NodeToNodeEncryptionOptions.Enabled to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.search_domain_no_node_encryption
import rego.v1

deny contains res if {
	input.type in {"AWS::OpenSearchService::Domain", "AWS::Elasticsearch::Domain"}
	vals := [v |
		c1 := input.attributes["NodeToNodeEncryptionOptions"]
		c2 := c1["Enabled"]
		v := c2
		v != null
	]
	not input.unknown_keys["NodeToNodeEncryptionOptions"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Search domain has no node-to-node encryption"])}
}

deny contains res if {
	input.type in {"AWS::OpenSearchService::Domain", "AWS::Elasticsearch::Domain"}
	vals := [v |
		c1 := input.attributes["NodeToNodeEncryptionOptions"]
		c2 := c1["Enabled"]
		v := c2
		v != null
	]
	not input.unknown_keys["NodeToNodeEncryptionOptions"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Search domain has no node-to-node encryption"])}
}
