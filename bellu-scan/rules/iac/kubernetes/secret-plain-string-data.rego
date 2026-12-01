# METADATA
# title: "Secret manifest holds plain text values"
# custom:
#   id: iac.k8s.secret-plain-string-data
#   severity: high
#   description: "Secret manifest holds plain text values. The value is readable without decoding."
#   resolution: "Use an external secret store."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.secret_plain_string_data
import rego.v1

deny contains res if {
	input.kind in {"Secret"}
	count(object.get(input, "stringData", {})) > 0
	res := {"msg": "Secret manifest holds plain text values", "path": ["stringData"]}
}
