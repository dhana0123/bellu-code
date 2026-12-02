# METADATA
# title: "Ansible get_url has no checksum"
# custom:
#   id: iac.ansible.get-url-no-checksum
#   severity: low
#   description: "A `get_url` task does not set `checksum`. The module cannot tell a changed or tampered file from the one that was reviewed."
#   resolution: "Set `checksum: sha256:<digest>` of the reviewed file."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [ansible]
package bellu.iac.ansible.get_url_no_checksum
import rego.v1

deny contains res if {
	some t in input.ansible_tasks
	t.module == "get_url"
	not t.args.checksum
	res := {
		"msg": sprintf("task %s downloads without a checksum", [t.name]),
		"path": t.at,
	}
}
