# METADATA
# title: "Key Vault has no purge protection"
# custom:
#   id: iac.arm.keyvault-no-purge-protection
#   severity: medium
#   description: "A Key Vault does not set `enablePurgeProtection` to true. A deleted vault or secret can be purged at once, so a mistake or an attacker can destroy keys for good."
#   resolution: "Set `enablePurgeProtection` to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [arm]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.arm.keyvault_no_purge_protection
import rego.v1

is_type(r, t) if {
	is_string(r.type)
	lower(r.type) == t
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.keyvault/vaults")
	not r.properties.enablePurgeProtection == true
	res := {
		"msg": sprintf("key vault %s has no purge protection", [r.name]),
		"path": array.concat(r.at, ["properties", "enablePurgeProtection"]),
	}
}
