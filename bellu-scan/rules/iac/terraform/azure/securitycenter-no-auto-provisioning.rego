# METADATA
# title: "Defender agent auto provisioning is off"
# custom:
#   id: iac.azure.securitycenter-no-auto-provisioning
#   severity: low
#   description: "Defender agent auto provisioning is off. New VMs are not monitored."
#   resolution: "Set auto_provision = On."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.azure.securitycenter_no_auto_provisioning
import rego.v1

deny contains res if {
	input.type == "azurerm_security_center_auto_provisioning"
	vals := [v |
		c1 := input.attributes["auto_provision"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Off"}
	res := {"msg": sprintf("%s: %s", [input.address, "Defender agent auto provisioning is off"])}
}
