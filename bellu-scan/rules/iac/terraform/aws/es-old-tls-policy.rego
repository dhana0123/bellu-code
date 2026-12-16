# METADATA
# title: "Elasticsearch domain allows TLS older than 1.2"
# custom:
#   id: iac.aws.es-old-tls-policy
#   severity: medium
#   description: "Elasticsearch domain allows TLS older than 1.2. Old protocol versions have known weaknesses."
#   resolution: "Set tls_security_policy = Policy-Min-TLS-1-2-2019-07."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.es_old_tls_policy
import rego.v1

deny contains res if {
	input.type == "aws_elasticsearch_domain"
	vals := [v |
		c1 := input.attributes["domain_endpoint_options"]
		is_array(c1)
		some e2 in c1
		c3 := e2["tls_security_policy"]
		v := c3
		v != null
	]
	some v in vals
	v in {"Policy-Min-TLS-1-0-2019-07"}
	res := {"msg": sprintf("%s: %s", [input.address, "Elasticsearch domain allows TLS older than 1.2"])}
}
