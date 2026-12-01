# METADATA
# title: "EKS API endpoint is public"
# custom:
#   id: iac.cfn.eks-public-endpoint
#   severity: high
#   description: "EKS API endpoint is public. The control plane is reachable from the internet."
#   resolution: "Set ResourcesVpcConfig.EndpointPublicAccess to false or restrict PublicAccessCidrs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.eks_public_endpoint
import rego.v1

deny contains res if {
	input.type == "AWS::EKS::Cluster"
	vals := [v |
		c1 := input.attributes["ResourcesVpcConfig"]
		c2 := c1["EndpointPublicAccess"]
		v := c2
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "EKS API endpoint is public"])}
}
