# METADATA
# title: "OpenAPI OAuth 2.0 scheme uses the implicit or password flow"
# custom:
#   id: iac.openapi.oauth-weak-flow
#   severity: medium
#   description: "An OAuth 2.0 scheme offers the implicit flow (tokens in the URL fragment) or the resource owner password flow (the client sees the password). Both are removed from the OAuth 2.0 security best practice."
#   resolution: "Use the authorization code flow with PKCE, or client credentials for services."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [openapi]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:AU-12", "NIST-800-53:AU-2", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:10.2", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.6", "SOC2:CC7.2"]
package bellu.iac.openapi.oauth_weak_flow
import rego.v1

schemes contains {"path": ["components", "securitySchemes", n], "s": s} if {
	some n, s in input.components.securitySchemes
	is_object(s)
}

schemes contains {"path": ["securityDefinitions", n], "s": s} if {
	some n, s in input.securityDefinitions
	is_object(s)
}

deny contains res if {
	some x in schemes
	x.s.type == "oauth2"
	some flow in ["implicit", "password"]
	x.s.flows[flow]
	res := {
		"msg": sprintf("the OAuth 2.0 %s flow is offered", [flow]),
		"path": array.concat(x.path, ["flows", flow]),
	}
}

deny contains res if {
	some x in schemes
	x.s.type == "oauth2"
	x.s.flow in {"implicit", "password"}
	res := {
		"msg": sprintf("the OAuth 2.0 %s flow is offered", [x.s.flow]),
		"path": array.concat(x.path, ["flow"]),
	}
}
