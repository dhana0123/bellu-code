# METADATA
# title: "Elasticsearch domain has no encryption at rest"
# custom:
#   id: iac.aws.es-no-encryption-at-rest
#   severity: high
#   description: "Elasticsearch domain has no encryption at rest. Unencrypted storage exposes data at rest."
#   resolution: "Set encrypt_at_rest.enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.es_no_encryption_at_rest
import rego.v1

deny contains res if {
	input.type == "aws_elasticsearch_domain"
	vals := [v |
		c1 := input.attributes["encrypt_at_rest"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["encrypt_at_rest"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Elasticsearch domain has no encryption at rest"])}
}

deny contains res if {
	input.type == "aws_elasticsearch_domain"
	vals := [v |
		c1 := input.attributes["encrypt_at_rest"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["encrypt_at_rest"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Elasticsearch domain has no encryption at rest"])}
}
