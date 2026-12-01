# METADATA
# title: "Subnet has no private Google access"
# custom:
#   id: iac.gcp.subnet-no-private-google-access
#   severity: low
#   description: "Subnet has no private Google access. Instances need public IPs to reach Google APIs."
#   resolution: "Set private_ip_google_access = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.subnet_no_private_google_access
import rego.v1

deny contains res if {
	input.type == "google_compute_subnetwork"
	vals := [v |
		c1 := input.attributes["private_ip_google_access"]
		v := c1
		v != null
	]
	not input.unknown_keys["private_ip_google_access"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Subnet has no private Google access"])}
}

deny contains res if {
	input.type == "google_compute_subnetwork"
	vals := [v |
		c1 := input.attributes["private_ip_google_access"]
		v := c1
		v != null
	]
	not input.unknown_keys["private_ip_google_access"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Subnet has no private Google access"])}
}
