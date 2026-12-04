# METADATA
# title: "Instance has the cloud-platform scope"
# custom:
#   id: iac.gcp.instance-full-api-scope
#   severity: high
#   description: "Instance has the cloud-platform scope. The instance can call every Google API its account can."
#   resolution: "List only the scopes the workload needs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.gcp.instance_full_api_scope
import rego.v1

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["service_account"]
		is_array(c1)
		some e2 in c1
		c3 := e2["scopes"]
		is_array(c3)
		some e4 in c3
		v := e4
		v != null
	]
	some v in vals
	v in {"cloud-platform"}
	res := {"msg": sprintf("%s: %s", [input.address, "Instance has the cloud-platform scope"])}
}
