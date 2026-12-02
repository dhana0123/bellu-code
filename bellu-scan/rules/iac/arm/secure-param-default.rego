# METADATA
# title: "Secure parameter has a literal default"
# custom:
#   id: iac.arm.secure-param-default
#   severity: high
#   description: "A parameter of type `securestring` or `secureObject` has a literal `defaultValue`. The secret is stored in the template, in version control."
#   resolution: "Remove the default, or generate it in the template (`[newGuid()]`), or read it from Key Vault."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [arm]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.arm.secure_param_default
import rego.v1

deny contains res if {
	some name, p in input.parameters
	is_string(p.type)
	lower(p.type) in {"securestring", "secureobject"}
	p.defaultValue != ""
	res := {
		"msg": sprintf("secure parameter %s has a literal default", [name]),
		"path": ["parameters", name, "defaultValue"],
	}
}
