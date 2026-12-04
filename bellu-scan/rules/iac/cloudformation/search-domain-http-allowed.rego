# METADATA
# title: "Search domain does not enforce HTTPS"
# custom:
#   id: iac.cfn.search-domain-http-allowed
#   severity: high
#   description: "Search domain does not enforce HTTPS. Clients can connect without TLS."
#   resolution: "Set DomainEndpointOptions.EnforceHTTPS to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.cfn.search_domain_http_allowed
import rego.v1

deny contains res if {
	input.type in {"AWS::OpenSearchService::Domain", "AWS::Elasticsearch::Domain"}
	vals := [v |
		c1 := input.attributes["DomainEndpointOptions"]
		c2 := c1["EnforceHTTPS"]
		v := c2
		v != null
	]
	not input.unknown_keys["DomainEndpointOptions"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Search domain does not enforce HTTPS"])}
}

deny contains res if {
	input.type in {"AWS::OpenSearchService::Domain", "AWS::Elasticsearch::Domain"}
	vals := [v |
		c1 := input.attributes["DomainEndpointOptions"]
		c2 := c1["EnforceHTTPS"]
		v := c2
		v != null
	]
	not input.unknown_keys["DomainEndpointOptions"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Search domain does not enforce HTTPS"])}
}
