# METADATA
# title: "Ingress injects raw configuration"
# custom:
#   id: iac.k8s.ingress-snippet-annotation
#   severity: high
#   description: "Ingress injects raw configuration. Snippet annotations allow code injection into the proxy."
#   resolution: "Remove the snippet annotation."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.k8s.ingress_snippet_annotation
import rego.v1

deny contains res if {
	input.kind in {"Ingress"}
	some key, _ in input.metadata.annotations
	regex.match(`(configuration|server|stream)-snippet$`, key)
	res := {"msg": "Ingress injects raw configuration", "path": ["metadata", "annotations"]}
}
