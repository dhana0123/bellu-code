# METADATA
# title: "Storage account accepts TLS 1.0 or 1.1"
# custom:
#   id: iac.arm.storage-old-tls
#   severity: medium
#   description: "A storage account sets `minimumTlsVersion` to TLS1_0 or TLS1_1. These versions have known weaknesses and are retired."
#   resolution: "Set `minimumTlsVersion` to TLS1_2."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [arm]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.arm.storage_old_tls
import rego.v1

is_type(r, t) if {
	is_string(r.type)
	lower(r.type) == t
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.storage/storageaccounts")
	r.properties.minimumTlsVersion in {"TLS1_0", "TLS1_1"}
	res := {
		"msg": sprintf("storage account %s accepts %s", [r.name, r.properties.minimumTlsVersion]),
		"path": array.concat(r.at, ["properties", "minimumTlsVersion"]),
	}
}
