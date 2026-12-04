# METADATA
# title: "Azure Pipelines container runs with extra privileges"
# custom:
#   id: iac.ci.azure-container-privileged
#   severity: high
#   description: "A container resource sets options such as `--privileged`, `--cap-add`, host namespaces or the Docker socket. Steps in the container can then control the agent host."
#   resolution: "Remove the options. Give the container only the access the steps need."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [azure-pipelines]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.ci.azure_container_privileged
import rego.v1
deny contains res if {
	some i, c in input.resources.containers
	is_string(c.options)
	regex.match(`--privileged|--cap-add|--(pid|ipc|net|network)[= ]host|docker\.sock`, c.options)
	res := {
		"msg": sprintf("container %s runs with extra privileges", [object.get(c, "container", "")]),
		"path": ["resources", "containers", i, "options"],
	}
}
