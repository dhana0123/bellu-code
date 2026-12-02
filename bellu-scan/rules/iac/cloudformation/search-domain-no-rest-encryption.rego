# METADATA
# title: "Search domain is not encrypted at rest"
# custom:
#   id: iac.cfn.search-domain-no-rest-encryption
#   severity: high
#   description: "Search domain is not encrypted at rest. Index data is stored unencrypted."
#   resolution: "Set EncryptionAtRestOptions.Enabled to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.search_domain_no_rest_encryption
import rego.v1

deny contains res if {
	input.type in {"AWS::OpenSearchService::Domain", "AWS::Elasticsearch::Domain"}
	vals := [v |
		c1 := input.attributes["EncryptionAtRestOptions"]
		c2 := c1["Enabled"]
		v := c2
		v != null
	]
	not input.unknown_keys["EncryptionAtRestOptions"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Search domain is not encrypted at rest"])}
}

deny contains res if {
	input.type in {"AWS::OpenSearchService::Domain", "AWS::Elasticsearch::Domain"}
	vals := [v |
		c1 := input.attributes["EncryptionAtRestOptions"]
		c2 := c1["Enabled"]
		v := c2
		v != null
	]
	not input.unknown_keys["EncryptionAtRestOptions"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Search domain is not encrypted at rest"])}
}
