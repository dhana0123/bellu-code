# METADATA
# title: "Pod edits the hosts file"
# custom:
#   id: iac.k8s.pod-host-aliases
#   severity: low
#   description: "Pod edits the hosts file. Name resolution can be overridden."
#   resolution: "Use DNS instead of hostAliases."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_host_aliases
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	count(object.get(spec, "hostAliases", [])) > 0
	res := {"msg": "Pod edits the hosts file", "path": ["pod_specs", i, "spec"]}
}
