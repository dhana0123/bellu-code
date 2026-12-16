# METADATA
# title: "Notebook allows proxy access"
# custom:
#   id: iac.gcp.notebook-proxy-access
#   severity: low
#   description: "Notebook allows proxy access. The notebook is reachable through the Google proxy."
#   resolution: "Set no_proxy_access = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.notebook_proxy_access
import rego.v1

deny contains res if {
	input.type == "google_notebooks_instance"
	vals := [v |
		c1 := input.attributes["no_proxy_access"]
		v := c1
		v != null
	]
	not input.unknown_keys["no_proxy_access"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Notebook allows proxy access"])}
}

deny contains res if {
	input.type == "google_notebooks_instance"
	vals := [v |
		c1 := input.attributes["no_proxy_access"]
		v := c1
		v != null
	]
	not input.unknown_keys["no_proxy_access"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Notebook allows proxy access"])}
}
