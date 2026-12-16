# METADATA
# title: "Secret Manager secret IAM binding grants access to everyone"
# custom:
#   id: iac.gcp.secret-iam-binding-public
#   severity: critical
#   description: "Secret Manager secret IAM binding grants access to everyone. allUsers and allAuthenticatedUsers include anyone on the internet."
#   resolution: "Name specific identities."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.gcp.secret_iam_binding_public
import rego.v1

deny contains res if {
	input.type == "google_secret_manager_secret_iam_binding"
	vals := [v |
		c1 := input.attributes["members"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	some v in vals
	v in {"allUsers", "allAuthenticatedUsers"}
	res := {"msg": sprintf("%s: %s", [input.address, "Secret Manager secret IAM binding grants access to everyone"])}
}
