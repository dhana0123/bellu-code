# METADATA
# title: "Pod has no securityContext"
# custom:
#   id: iac.k8s.pod-no-security-context
#   severity: low
#   description: "Pod has no securityContext. No pod-level hardening is applied."
#   resolution: "Add a securityContext."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_no_security_context
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	not spec.securityContext
	res := {"msg": "Pod has no securityContext", "path": ["pod_specs", i, "spec"]}
}
