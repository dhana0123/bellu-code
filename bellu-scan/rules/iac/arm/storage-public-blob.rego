# METADATA
# title: "Storage account allows public blob access"
# custom:
#   id: iac.arm.storage-public-blob
#   severity: high
#   description: "A storage account sets `allowBlobPublicAccess` to true. A container can then be made readable by anyone on the internet."
#   resolution: "Set `allowBlobPublicAccess` to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [arm]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.arm.storage_public_blob
import rego.v1

is_type(r, t) if {
	is_string(r.type)
	lower(r.type) == t
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.storage/storageaccounts")
	r.properties.allowBlobPublicAccess == true
	res := {
		"msg": sprintf("storage account %s allows public blobs", [r.name]),
		"path": array.concat(r.at, ["properties", "allowBlobPublicAccess"]),
	}
}
