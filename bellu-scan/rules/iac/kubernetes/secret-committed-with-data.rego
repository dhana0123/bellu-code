# METADATA
# title: "Secret manifest holds data"
# custom:
#   id: iac.k8s.secret-committed-with-data
#   severity: medium
#   description: "Secret manifest holds data. Secret values in source control are exposed to everyone with access."
#   resolution: "Use an external secret store."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.secret_committed_with_data
import rego.v1

deny contains res if {
	input.kind in {"Secret"}
	count(object.get(input, "data", {})) > 0
	res := {"msg": "Secret manifest holds data", "path": ["data"]}
}
