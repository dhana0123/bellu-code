# METADATA
# title: "Ansible task makes a file writable by everyone"
# custom:
#   id: iac.ansible.world-writable-mode
#   severity: high
#   description: "A task sets a file mode that gives write access to others (for example `0777` or `o+w`). Any local user can then change the file."
#   resolution: "Use a mode without the write bit for others, for example `0644` or `0750`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [ansible]
package bellu.iac.ansible.world_writable_mode
import rego.v1

deny contains res if {
	some t in input.ansible_tasks
	mode := sprintf("%v", [t.args.mode])
	world_writable(mode)
	res := {
		"msg": sprintf("task %s sets the mode %s", [t.name, mode]),
		"path": array.concat(t.at, [t.key, "mode"]),
	}
}

world_writable(m) if regex.match(`^[0-7]?[0-7]{2}[2367]$`, m)

world_writable(m) if regex.match(`(^|,)(o|a|ugo)[+=][rx]*w`, m)
