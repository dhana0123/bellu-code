# METADATA
# title: "Elasticsearch domain does not enforce HTTPS"
# custom:
#   id: iac.aws.es-https-not-enforced
#   severity: high
#   description: "Elasticsearch domain does not enforce HTTPS. Clients can connect without TLS."
#   resolution: "Set domain_endpoint_options.enforce_https = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.es_https_not_enforced
import rego.v1

deny contains res if {
	input.type == "aws_elasticsearch_domain"
	vals := [v |
		c1 := input.attributes["domain_endpoint_options"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enforce_https"]
		v := c3
		v != null
	]
	not input.unknown_keys["domain_endpoint_options"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Elasticsearch domain does not enforce HTTPS"])}
}

deny contains res if {
	input.type == "aws_elasticsearch_domain"
	vals := [v |
		c1 := input.attributes["domain_endpoint_options"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enforce_https"]
		v := c3
		v != null
	]
	not input.unknown_keys["domain_endpoint_options"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Elasticsearch domain does not enforce HTTPS"])}
}
