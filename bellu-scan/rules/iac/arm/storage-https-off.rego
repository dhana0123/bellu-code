# METADATA
# title: "Storage account allows plain HTTP"
# custom:
#   id: iac.arm.storage-https-off
#   severity: high
#   description: "A storage account sets `supportsHttpsTrafficOnly` to false. Requests can then use HTTP and send keys and data without encryption."
#   resolution: "Set `supportsHttpsTrafficOnly` to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [arm]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.arm.storage_https_off
import rego.v1

is_type(r, t) if {
	is_string(r.type)
	lower(r.type) == t
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.storage/storageaccounts")
	r.properties.supportsHttpsTrafficOnly == false
	res := {
		"msg": sprintf("storage account %s allows HTTP", [r.name]),
		"path": array.concat(r.at, ["properties", "supportsHttpsTrafficOnly"]),
	}
}
