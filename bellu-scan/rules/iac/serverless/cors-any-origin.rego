# METADATA
# title: "Serverless HTTP endpoint allows every origin"
# custom:
#   id: iac.sls.cors-any-origin
#   severity: medium
#   description: "An `http` event sets `cors: true`, which allows every origin, or lists `*` as an origin. Any web page can then call the endpoint with the visitor's credentials."
#   resolution: "List the origins that need access under `cors.origins`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [serverless]
package bellu.iac.sls.cors_any_origin
import rego.v1

any_origin(c) if c == true

any_origin(c) if {
	is_object(c)
	c.origin == "*"
}

any_origin(c) if {
	is_object(c)
	"*" in object.get(c, "origins", [])
}

deny contains res if {
	some name, fn in input.functions
	is_object(fn)
	some i, ev in object.get(fn, "events", [])
	c := ev.http.cors
	any_origin(c)
	res := {
		"msg": sprintf("function %s allows every origin", [name]),
		"path": ["functions", name, "events", i, "http", "cors"],
	}
}
