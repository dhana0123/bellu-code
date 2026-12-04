# METADATA
# title: "App Service does not require HTTPS"
# custom:
#   id: iac.arm.webapp-https-only-off
#   severity: medium
#   description: "A web app does not set `httpsOnly` to true. Clients can use HTTP, so cookies and tokens can cross the network in clear text."
#   resolution: "Set `httpsOnly` to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [arm]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.arm.webapp_https_only_off
import rego.v1

is_type(r, t) if {
	is_string(r.type)
	lower(r.type) == t
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.web/sites")
	not r.properties.httpsOnly == true
	res := {
		"msg": sprintf("web app %s does not require HTTPS", [r.name]),
		"path": array.concat(r.at, ["properties", "httpsOnly"]),
	}
}
