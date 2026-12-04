# METADATA
# title: "RDP port is open to the internet"
# custom:
#   id: iac.cfn.sg-rdp-open-to-internet
#   severity: high
#   description: "RDP port is open to the internet. Exposing RDP to every address invites brute force and exploitation."
#   resolution: "Limit port 3389 to a bastion or VPN range."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-5.2", "NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.cfn.sg_rdp_open_to_internet
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::SecurityGroup"
	some r in input.attributes.SecurityGroupIngress
	r.CidrIp == "0.0.0.0/0"
	is_number(r.FromPort)
	is_number(r.ToPort)
	r.FromPort <= 3389
	3389 <= r.ToPort
	res := {"msg": sprintf("%s: RDP is open to the internet", [input.address])}
}

deny contains res if {
	input.type == "AWS::EC2::SecurityGroupIngress"
	input.attributes.CidrIp == "0.0.0.0/0"
	is_number(input.attributes.FromPort)
	is_number(input.attributes.ToPort)
	input.attributes.FromPort <= 3389
	3389 <= input.attributes.ToPort
	res := {"msg": sprintf("%s: RDP is open to the internet", [input.address])}
}
