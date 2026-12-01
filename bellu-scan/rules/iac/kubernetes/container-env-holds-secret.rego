# METADATA
# title: "Container sets a secret as a literal env value"
# custom:
#   id: iac.k8s.container-env-holds-secret
#   severity: high
#   description: "Container sets a secret as a literal env value. The value is stored in the manifest and the API."
#   resolution: "Use valueFrom with a Secret reference."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_env_holds_secret
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	some e in object.get(c, "env", [])
	regex.match(`(?i)(password|passwd|secret|token|api_?key|private_?key)`, e.name)
	object.get(e, "value", "") != ""
	res := {
		"msg": sprintf("container %s: Container sets a secret as a literal env value", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
