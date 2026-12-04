# METADATA
# title: "Serverless HTTP endpoint has no authorizer"
# custom:
#   id: iac.sls.http-no-authorizer
#   severity: medium
#   description: "A function has an `http` event with no `authorizer` and no `private: true`. Anyone on the internet can call it."
#   resolution: "Add an `authorizer` (IAM, Cognito or a Lambda authorizer), or set `private: true` to require an API key."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [serverless]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.7"]
package bellu.iac.sls.http_no_authorizer
import rego.v1

deny contains res if {
	some name, fn in input.functions
	is_object(fn)
	some i, ev in object.get(fn, "events", [])
	h := ev.http
	is_object(h)
	not h.authorizer
	not h.private == true
	res := {
		"msg": sprintf("function %s has a public HTTP endpoint", [name]),
		"path": ["functions", name, "events", i, "http"],
	}
}
