# METADATA
# title: "OpenAPI operation has no security requirement"
# custom:
#   id: iac.openapi.operation-no-security
#   severity: medium
#   description: "The API defines no global `security` and an operation has none of its own. Clients can call it without any authentication."
#   resolution: "Add a global `security` list, or a `security` list on the operation (an empty list marks a public operation on purpose)."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [openapi]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.openapi.operation_no_security
import rego.v1

methods := {"get", "put", "post", "delete", "options", "head", "patch", "trace"}

deny contains res if {
	count(object.get(input, "security", [])) == 0
	some p, item in input.paths
	is_object(item)
	some m, op in item
	lower(m) in methods
	is_object(op)
	not op.security
	res := {
		"msg": sprintf("%s %s has no security requirement", [upper(m), p]),
		"path": ["paths", p, m],
	}
}
