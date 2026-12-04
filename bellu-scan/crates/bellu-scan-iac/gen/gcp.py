"""Google Cloud Terraform rules, written from Google Cloud documentation and
the CIS Google Cloud Platform Foundation Benchmark topics. Original text."""
from lib import Block
from tf import *

CL = "gcp"
PUBLIC = ["allUsers", "allAuthenticatedUsers"]


def e(*a, **k):
    emit(CL, *a, **k)


def iam_public(slug, rtype, label, sev="high", binding=False):
    if binding:
        e(f"{slug}-binding-public", sev, rtype, f"{label} IAM binding grants access to everyone",
          "allUsers and allAuthenticatedUsers include anyone on the internet.", "Name specific identities.",
          Eq("members[*]", PUBLIC, ["user:admin@example.com"]))
    else:
        e(f"{slug}-member-public", sev, rtype, f"{label} IAM member grants access to everyone",
          "allUsers and allAuthenticatedUsers include anyone on the internet.", "Name a specific identity.",
          Eq("member", PUBLIC, "user:admin@example.com"))


def fw_custom(slug, sev, title, why, fix, port):
    if port:
        cond = f'''
port_open if {{
	some a in input.attributes.allow
	a.protocol in {{"tcp", "all"}}
	some p in a.ports
	p == "{port}"
}}
'''
    else:
        cond = ''
    any_port = '''
port_open if {
	some a in input.attributes.allow
	a.protocol == "all"
}

port_open if {
	some a in input.attributes.allow
	a.protocol == "tcp"
	not a.ports
}
'''
    body = f'''
open_source if "0.0.0.0/0" in input.attributes.source_ranges

open_source if "::/0" in input.attributes.source_ranges

ingress if object.get(input.attributes, "direction", "INGRESS") == "INGRESS"
{cond}{any_port}
deny contains res if {{
	input.type == "google_compute_firewall"
	ingress
	object.get(input.attributes, "disabled", false) != true
	open_source
	port_open
	res := {{"msg": sprintf("%s: {title}", [input.address])}}
}}
'''
    p = f'ports    = ["{port}"]' if port else 'ports    = ["8080"]'
    fail = f'resource "google_compute_firewall" "main" {{\n  source_ranges = ["0.0.0.0/0"]\n  allow {{\n    protocol = "tcp"\n    {p}\n  }}\n}}\n'
    ok = f'resource "google_compute_firewall" "main" {{\n  source_ranges = ["10.0.0.0/8"]\n  allow {{\n    protocol = "tcp"\n    {p}\n  }}\n}}\n'
    if port is None:
        fail = 'resource "google_compute_firewall" "main" {\n  source_ranges = ["0.0.0.0/0"]\n  allow {\n    protocol = "all"\n  }\n}\n'
        ok = 'resource "google_compute_firewall" "main" {\n  source_ranges = ["0.0.0.0/0"]\n  allow {\n    protocol = "tcp"\n    ports    = ["443"]\n  }\n}\n'
    emit_custom(CL, slug, sev, title, why, fix, body, fail, ok)


def flag(slug, name, bad, label, sev="low", why="The flag weakens logging or access control."):
    body = f'''
deny contains res if {{
	input.type == "google_sql_database_instance"
	some s in input.attributes.settings
	some f in s.database_flags
	f.name == "{name}"
	f.value == "{bad}"
	res := {{"msg": sprintf("%s: {label}", [input.address])}}
}}
'''
    def make(v):
        return (f'resource "google_sql_database_instance" "main" {{\n  settings {{\n    database_flags {{\n      name  = "{name}"\n'
                f'      value = "{v}"\n    }}\n  }}\n}}\n')
    good = "on" if bad == "off" else "off"
    emit_custom(CL, slug, sev, label, why, f"Set the {name} flag to {good}.", body, make(bad), make(good))


def run():
    # ---- IAM exposure ----
    for slug, t, label, sev in [
        ("storage-bucket", "google_storage_bucket_iam", "Storage bucket", "critical"),
        ("bigquery-dataset", "google_bigquery_dataset_iam", "BigQuery dataset", "critical"),
        ("kms-key", "google_kms_crypto_key_iam", "KMS key", "critical"),
        ("kms-keyring", "google_kms_key_ring_iam", "KMS key ring", "critical"),
        ("pubsub-topic", "google_pubsub_topic_iam", "Pub/Sub topic", "high"),
        ("pubsub-subscription", "google_pubsub_subscription_iam", "Pub/Sub subscription", "high"),
        ("cloud-run", "google_cloud_run_service_iam", "Cloud Run service", "high"),
        ("function", "google_cloudfunctions_function_iam", "Cloud Function", "high"),
        ("secret", "google_secret_manager_secret_iam", "Secret Manager secret", "critical"),
        ("artifact-registry", "google_artifact_registry_repository_iam", "Artifact Registry repository", "high"),
        ("compute-instance", "google_compute_instance_iam", "Compute instance", "high"),
        ("service-account", "google_service_account_iam", "Service account", "critical"),
        ("project", "google_project_iam", "Project", "critical"),
        ("folder", "google_folder_iam", "Folder", "critical"),
        ("organization", "google_organization_iam", "Organization", "critical"),
    ]:
        iam_public(f"{slug}-iam", f"{t}_member", label, sev)
    for slug, t, label, sev in [
        ("storage-bucket", "google_storage_bucket_iam", "Storage bucket", "critical"),
        ("bigquery-dataset", "google_bigquery_dataset_iam", "BigQuery dataset", "critical"),
        ("kms-key", "google_kms_crypto_key_iam", "KMS key", "critical"),
        ("pubsub-topic", "google_pubsub_topic_iam", "Pub/Sub topic", "high"),
        ("cloud-run", "google_cloud_run_service_iam", "Cloud Run service", "high"),
        ("function", "google_cloudfunctions_function_iam", "Cloud Function", "high"),
        ("secret", "google_secret_manager_secret_iam", "Secret Manager secret", "critical"),
        ("project", "google_project_iam", "Project", "critical"),
    ]:
        iam_public(f"{slug}-iam", f"{t}_binding", label, sev, binding=True)
    for t, label in [("google_project_iam_member", "project"), ("google_folder_iam_member", "folder"),
                     ("google_organization_iam_member", "organization")]:
        e(f"{label}-member-primitive-role", "medium", t, f"IAM member at {label} level has a primitive role",
          "Owner and editor include far more permissions than most users need.", "Use a predefined or custom role.",
          Eq("role", ["roles/owner", "roles/editor"], "roles/viewer"))
    for t, label in [("google_project_iam_binding", "project"), ("google_folder_iam_binding", "folder"),
                     ("google_organization_iam_binding", "organization")]:
        e(f"{label}-binding-primitive-role", "medium", t, f"IAM binding at {label} level has a primitive role",
          "Owner and editor include far more permissions than most users need.", "Use a predefined or custom role.",
          Eq("role", ["roles/owner", "roles/editor"], "roles/viewer"))
    e("project-member-sa-impersonation-role", "medium", "google_project_iam_member", "Project-wide service account impersonation role",
      "The member can act as every service account in the project.", "Grant the role on one service account.",
      Eq("role", ["roles/iam.serviceAccountUser", "roles/iam.serviceAccountTokenCreator"], "roles/viewer"))
    e("project-binding-sa-impersonation-role", "medium", "google_project_iam_binding", "Project-wide service account impersonation role",
      "The members can act as every service account in the project.", "Grant the role on one service account.",
      Eq("role", ["roles/iam.serviceAccountUser", "roles/iam.serviceAccountTokenCreator"], "roles/viewer"))
    e("default-service-accounts-kept", "medium", "google_project_default_service_accounts", "Default service accounts are kept with full roles",
      "Default accounts have the editor role.", "Set action = DELETE or DEPRIVILEGE.", Eq("action", "KEEP", "DEPRIVILEGE"))
    e("storage-default-object-acl-public", "high", "google_storage_default_object_access_control", "Default object ACL grants access to everyone",
      "New objects become public.", "Name specific entities.", Eq("entity", PUBLIC, "user-admin@example.com"))
    e("storage-bucket-acl-public", "high", "google_storage_bucket_access_control", "Bucket ACL grants access to everyone",
      "Objects become public.", "Name specific entities.", Eq("entity", PUBLIC, "user-admin@example.com"))
    # ---- storage ----
    e("storage-no-uniform-access", "medium", "google_storage_bucket", "Bucket does not use uniform access control",
      "Object ACLs make access harder to review.", "Set uniform_bucket_level_access = true.", NotTrue("uniform_bucket_level_access"))
    e("storage-public-access-not-prevented", "medium", "google_storage_bucket", "Bucket does not enforce public access prevention",
      "Objects can be made public.", "Set public_access_prevention = enforced.", NotIn("public_access_prevention", ["enforced"], "inherited", absent_fails=True))
    e("storage-no-versioning", "low", "google_storage_bucket", "Bucket versioning is off", "Overwritten objects cannot be recovered.",
      "Set versioning.enabled = true.", NotTrue("versioning[].enabled"))
    e("storage-no-access-logs", "low", "google_storage_bucket", "Bucket has no access logging", "Requests cannot be audited.",
      "Add a logging block.", Absent("logging[]", {"log_bucket": "logs"}))
    e("storage-no-cmek", "low", "google_storage_bucket", "Bucket does not use a customer managed key", "Objects use a Google-managed key.",
      "Add an encryption block.", Absent("encryption[]", {"default_kms_key_name": "projects/p/locations/l/keyRings/r/cryptoKeys/k"}))
    # ---- compute ----
    fw_custom("firewall-ssh-open", "high", "Firewall allows SSH from the internet", "The management port is exposed to attackers.",
              "Limit source_ranges to trusted addresses.", "22")
    fw_custom("firewall-rdp-open", "high", "Firewall allows RDP from the internet", "The management port is exposed to attackers.",
              "Limit source_ranges to trusted addresses.", "3389")
    fw_custom("firewall-all-ports-open", "high", "Firewall allows all ports from the internet", "Every service on the network is exposed.",
              "Limit source_ranges and ports.", None)
    e("firewall-all-protocols", "medium", "google_compute_firewall", "Firewall rule allows every protocol", "Unneeded protocols widen the attack surface.",
      "List the protocols the workload needs.", Eq("allow[].protocol", "all", "tcp"))
    e("firewall-no-logging", "low", "google_compute_firewall", "Firewall rule has no logging", "Allowed or denied traffic cannot be reviewed.",
      "Add log_config.", Absent("log_config[]", {"metadata": "INCLUDE_ALL_METADATA"}))
    e("instance-public-ip", "medium", "google_compute_instance", "Compute instance has a public IP", "The instance is reachable from the internet.",
      "Remove access_config.", Present("network_interface[].access_config[]", {"nat_ip": "203.0.113.5"}))
    e("instance-ip-forwarding", "medium", "google_compute_instance", "Compute instance can forward IP traffic", "The instance can route traffic between networks.",
      "Set can_ip_forward = false.", IsTrue("can_ip_forward"))
    e("instance-project-ssh-keys", "medium", "google_compute_instance", "Instance accepts project-wide SSH keys", "Any project key can log in to the instance.",
      "Set metadata block-project-ssh-keys = true.", NotTrue("metadata.block-project-ssh-keys"))
    e("instance-no-os-login", "medium", "google_compute_instance", "Instance does not use OS Login", "SSH keys are not tied to IAM identities.",
      "Set metadata enable-oslogin = true.", NotTrue("metadata.enable-oslogin"))
    e("instance-serial-port", "medium", "google_compute_instance", "Instance enables the serial port", "The serial console bypasses network controls.",
      "Remove metadata serial-port-enable.", IsTrue("metadata.serial-port-enable"))
    e("instance-no-secure-boot", "low", "google_compute_instance", "Instance has Secure Boot off", "Boot-level malware is not blocked.",
      "Set shielded_instance_config.enable_secure_boot = true.", NotTrue("shielded_instance_config[].enable_secure_boot"))
    e("instance-no-vtpm", "low", "google_compute_instance", "Instance has vTPM off", "Boot integrity cannot be measured.",
      "Set shielded_instance_config.enable_vtpm = true.", NotTrue("shielded_instance_config[].enable_vtpm"))
    e("instance-no-integrity-monitoring", "low", "google_compute_instance", "Instance has integrity monitoring off", "Boot changes are not detected.",
      "Set shielded_instance_config.enable_integrity_monitoring = true.", NotTrue("shielded_instance_config[].enable_integrity_monitoring"))
    e("instance-default-service-account", "medium", "google_compute_instance", "Instance uses the default service account",
      "The default account has the editor role.", "Set service_account.email.", Absent("service_account[].email", "app@p.iam.gserviceaccount.com"))
    e("instance-full-api-scope", "high", "google_compute_instance", "Instance has the cloud-platform scope", "The instance can call every Google API its account can.",
      "List only the scopes the workload needs.",
      Eq("service_account[].scopes[*]", "cloud-platform", "https://www.googleapis.com/auth/logging.write"))
    e("instance-raw-boot-disk-key", "high", "google_compute_instance", "Instance boot disk uses a raw encryption key", "Raw keys are stored in state files.",
      "Use a KMS key.", Present("boot_disk[].disk_encryption_key_raw", "c2VjcmV0"))
    e("template-public-ip", "medium", "google_compute_instance_template", "Instance template assigns a public IP", "Instances become reachable from the internet.",
      "Remove access_config.", Present("network_interface[].access_config[]", {"nat_ip": "203.0.113.5"}))
    e("template-ip-forwarding", "medium", "google_compute_instance_template", "Instance template allows IP forwarding", "Instances can route traffic.",
      "Set can_ip_forward = false.", IsTrue("can_ip_forward"))
    e("disk-raw-key", "high", "google_compute_disk", "Disk uses a raw encryption key", "Raw keys are stored in state files.",
      "Use a KMS key.", Present("disk_encryption_key[].raw_key", "c2VjcmV0"))
    e("snapshot-raw-key", "high", "google_compute_snapshot", "Snapshot uses a raw encryption key", "Raw keys are stored in state files.",
      "Use a KMS key.", Present("snapshot_encryption_key[].raw_key", "c2VjcmV0"))
    e("disk-no-cmek", "low", "google_compute_disk", "Disk does not use a customer managed key", "The disk uses a Google-managed key.",
      "Set disk_encryption_key.kms_key_self_link.", Absent("disk_encryption_key[]", {"kms_key_self_link": "projects/p/keys/k"}))
    e("subnet-no-private-google-access", "low", "google_compute_subnetwork", "Subnet has no private Google access", "Instances need public IPs to reach Google APIs.",
      "Set private_ip_google_access = true.", NotTrue("private_ip_google_access"))
    e("subnet-no-flow-logs", "low", "google_compute_subnetwork", "Subnet has no flow logs", "Traffic cannot be reviewed.",
      "Add log_config.", Absent("log_config[]", {"aggregation_interval": "INTERVAL_5_SEC"}))
    e("ssl-policy-old-tls", "medium", "google_compute_ssl_policy", "SSL policy allows TLS older than 1.2", "Old protocol versions have known weaknesses.",
      "Set min_tls_version = TLS_1_2.", NotIn("min_tls_version", ["TLS_1_2"], "TLS_1_0", absent_fails=True))
    e("https-proxy-no-ssl-policy", "medium", "google_compute_target_https_proxy", "HTTPS proxy has no SSL policy", "The default policy allows old TLS versions.",
      "Set ssl_policy.", Absent("ssl_policy", "projects/p/global/sslPolicies/s"))
    e("network-auto-subnets", "low", "google_compute_network", "Network creates subnets automatically", "Auto mode creates a subnet in every region.",
      "Set auto_create_subnetworks = false.", NotFalse("auto_create_subnetworks"))
    e("project-metadata-no-os-login", "medium", "google_compute_project_metadata", "Project metadata does not enable OS Login",
      "SSH keys are not tied to IAM identities.", "Set enable-oslogin = true.", NotTrue("metadata.enable-oslogin"))
    # ---- GKE ----
    e("gke-legacy-abac", "high", "google_container_cluster", "GKE legacy ABAC is on", "Legacy authorization grants broad access.",
      "Set enable_legacy_abac = false.", IsTrue("enable_legacy_abac"))
    e("gke-not-private", "medium", "google_container_cluster", "GKE nodes are not private", "Nodes get public IPs.",
      "Add private_cluster_config.", Absent("private_cluster_config[]", {"enable_private_nodes": True}))
    e("gke-no-authorized-networks", "medium", "google_container_cluster", "GKE has no master authorized networks", "Any address can reach the API server.",
      "Add master_authorized_networks_config.", Absent("master_authorized_networks_config[]", {"cidr_blocks": Block({"cidr_block": "10.0.0.0/8"})}))
    e("gke-authorized-network-open", "high", "google_container_cluster", "GKE API server is open to all addresses", "Anyone can reach the API server.",
      "Restrict cidr_block.", Eq("master_authorized_networks_config[].cidr_blocks[].cidr_block", "0.0.0.0/0", "10.0.0.0/8"))
    e("gke-no-network-policy", "medium", "google_container_cluster", "GKE network policy is off", "Pods can talk to every other pod.",
      "Set network_policy.enabled = true.", NotTrue("network_policy[].enabled"))
    e("gke-no-logging", "medium", "google_container_cluster", "GKE logging is off", "Cluster activity is not recorded.",
      "Do not set logging_service to none.", Eq("logging_service", "none", "logging.googleapis.com/kubernetes"))
    e("gke-no-monitoring", "medium", "google_container_cluster", "GKE monitoring is off", "Cluster health is not collected.",
      "Do not set monitoring_service to none.", Eq("monitoring_service", "none", "monitoring.googleapis.com/kubernetes"))
    e("gke-client-certificate", "high", "google_container_cluster", "GKE issues client certificates", "Client certificates cannot be revoked.",
      "Set issue_client_certificate = false.", IsTrue("master_auth[].client_certificate_config[].issue_client_certificate"))
    e("gke-no-labels", "low", "google_container_cluster", "GKE cluster has no resource labels", "Ownership and cost cannot be traced.",
      "Set resource_labels.", Absent("resource_labels", {"team": "platform"}))
    e("gke-no-workload-identity", "medium", "google_container_cluster", "GKE has no workload identity", "Pods use node credentials.",
      "Add workload_identity_config.", Absent("workload_identity_config[]", {"workload_pool": "p.svc.id.goog"}))
    e("gke-no-release-channel", "low", "google_container_cluster", "GKE has no release channel", "Upgrades are not managed.",
      "Add release_channel.", Absent("release_channel[]", {"channel": "REGULAR"}))
    e("gke-no-ip-alias", "low", "google_container_cluster", "GKE is not VPC-native", "Pod IPs are not routable and not covered by VPC controls.",
      "Add ip_allocation_policy.", Absent("ip_allocation_policy[]", {"cluster_ipv4_cidr_block": "/16"}))
    e("gke-secrets-not-encrypted", "medium", "google_container_cluster", "GKE application-layer secrets encryption is off",
      "Secrets in etcd use only the default encryption.", "Set database_encryption.state = ENCRYPTED.",
      NotIn("database_encryption[].state", ["ENCRYPTED"], "DECRYPTED", absent_fails=True))
    e("gke-no-shielded-nodes", "medium", "google_container_cluster", "GKE shielded nodes are off", "Node boot integrity is not verified.",
      "Set enable_shielded_nodes = true.", Eq("enable_shielded_nodes", False, True))
    e("gke-default-node-service-account", "medium", "google_container_cluster", "GKE nodes use the default service account",
      "The default account has the editor role.", "Set node_config.service_account.", Absent("node_config[].service_account", "nodes@p.iam.gserviceaccount.com"))
    e("gke-pool-no-auto-repair", "low", "google_container_node_pool", "Node pool auto repair is off", "Unhealthy nodes stay in service.",
      "Set management.auto_repair = true.", NotTrue("management[].auto_repair"))
    e("gke-pool-no-auto-upgrade", "low", "google_container_node_pool", "Node pool auto upgrade is off", "Nodes miss security patches.",
      "Set management.auto_upgrade = true.", NotTrue("management[].auto_upgrade"))
    e("gke-pool-default-service-account", "medium", "google_container_node_pool", "Node pool uses the default service account",
      "The default account has the editor role.", "Set node_config.service_account.", Absent("node_config[].service_account", "nodes@p.iam.gserviceaccount.com"))
    e("gke-pool-metadata-exposed", "medium", "google_container_node_pool", "Node pool exposes the full metadata server",
      "Pods can read node credentials.", "Set workload_metadata_config.mode = GKE_METADATA.",
      Eq("node_config[].workload_metadata_config[].mode", "GCE_METADATA", "GKE_METADATA"))
    # ---- SQL ----
    e("sql-public-ipv4", "medium", "google_sql_database_instance", "Cloud SQL has a public IPv4 address", "The instance is reachable from the internet.",
      "Set ip_configuration.ipv4_enabled = false.", NotFalse("settings[].ip_configuration[].ipv4_enabled"))
    e("sql-authorized-network-open", "high", "google_sql_database_instance", "Cloud SQL accepts connections from any address", "Anyone can try to connect.",
      "Restrict authorized_networks.", Eq("settings[].ip_configuration[].authorized_networks[].value", "0.0.0.0/0", "10.0.0.0/8"))
    e("sql-ssl-not-required", "high", "google_sql_database_instance", "Cloud SQL does not require SSL", "Connections can be made without TLS.",
      "Set ip_configuration.require_ssl = true.", NotTrue("settings[].ip_configuration[].require_ssl"))
    e("sql-no-backups", "medium", "google_sql_database_instance", "Cloud SQL backups are off", "Data cannot be restored.",
      "Set backup_configuration.enabled = true.", NotTrue("settings[].backup_configuration[].enabled"))
    e("sql-no-pitr", "low", "google_sql_database_instance", "Cloud SQL point-in-time recovery is off", "Data can only be restored to a backup time.",
      "Set point_in_time_recovery_enabled = true.", Falsy("settings[].backup_configuration[].point_in_time_recovery_enabled"))
    e("sql-no-deletion-protection", "low", "google_sql_database_instance", "Cloud SQL has no deletion protection", "The instance can be deleted by one API call.",
      "Set deletion_protection = true.", NotTrue("deletion_protection"))
    flag("sql-flag-local-infile-on", "local_infile", "on", "Cloud SQL enables local_infile", "medium",
         "Clients can load local files into the server.")
    flag("sql-flag-log-connections-off", "log_connections", "off", "Cloud SQL does not log connections")
    flag("sql-flag-log-disconnections-off", "log_disconnections", "off", "Cloud SQL does not log disconnections")
    flag("sql-flag-log-checkpoints-off", "log_checkpoints", "off", "Cloud SQL does not log checkpoints")
    flag("sql-flag-log-lock-waits-off", "log_lock_waits", "off", "Cloud SQL does not log lock waits")
    flag("sql-flag-cross-db-ownership-on", "cross db ownership chaining", "on", "Cloud SQL enables cross-database ownership chaining", "medium",
         "Permissions leak between databases.")
    flag("sql-flag-contained-auth-on", "contained database authentication", "on", "Cloud SQL enables contained database authentication", "medium",
         "Users can authenticate without a server login.")
    # ---- data & messaging ----
    e("bigquery-dataset-public-group", "high", "google_bigquery_dataset", "BigQuery dataset is open to all authenticated users",
      "Any Google account can read the data.", "Name specific groups.", Eq("access[].special_group", "allAuthenticatedUsers", "projectOwners"))
    e("bigquery-dataset-no-cmek", "low", "google_bigquery_dataset", "BigQuery dataset has no customer managed key", "Data uses a Google-managed key.",
      "Add default_encryption_configuration.", Absent("default_encryption_configuration[]", {"kms_key_name": "projects/p/keys/k"}))
    e("bigquery-table-no-cmek", "low", "google_bigquery_table", "BigQuery table has no customer managed key", "Data uses a Google-managed key.",
      "Add encryption_configuration.", Absent("encryption_configuration[]", {"kms_key_name": "projects/p/keys/k"}))
    e("kms-key-no-rotation", "medium", "google_kms_crypto_key", "KMS key has no rotation period", "Long-lived key material raises the impact of a leak.",
      "Set rotation_period.", Absent("rotation_period", "7776000s"))
    e("pubsub-topic-no-cmek", "low", "google_pubsub_topic", "Pub/Sub topic has no customer managed key", "Messages use a Google-managed key.",
      "Set kms_key_name.", Absent("kms_key_name", "projects/p/keys/k"))
    e("dns-dnssec-off", "medium", "google_dns_managed_zone", "DNS zone has DNSSEC off", "Responses can be forged.",
      "Set dnssec_config.state = on.", Eq("dnssec_config[].state", "off", "on"))
    e("dns-dnssec-rsasha1", "medium", "google_dns_managed_zone", "DNS zone signs with RSASHA1", "RSASHA1 is deprecated.",
      "Use rsasha256 or stronger.", Eq("dnssec_config[].default_key_specs[].algorithm", "rsasha1", "rsasha256"))
    e("function-ingress-all", "medium", "google_cloudfunctions_function", "Cloud Function accepts traffic from anywhere", "The function is reachable from the internet.",
      "Set ingress_settings = ALLOW_INTERNAL_ONLY.", Eq("ingress_settings", "ALLOW_ALL", "ALLOW_INTERNAL_ONLY"))
    e("function2-ingress-all", "medium", "google_cloudfunctions2_function", "Cloud Function accepts traffic from anywhere", "The function is reachable from the internet.",
      "Set ingress_settings = ALLOW_INTERNAL_ONLY.", Eq("service_config[].ingress_settings", "ALLOW_ALL", "ALLOW_INTERNAL_ONLY"))
    e("function-http-not-secure", "medium", "google_cloudfunctions_function", "Cloud Function allows plain HTTP", "Calls can be made without TLS.",
      "Set https_trigger_security_level = SECURE_ALWAYS.", Eq("https_trigger_security_level", "SECURE_OPTIONAL", "SECURE_ALWAYS"))
    e("cloud-run-ingress-all", "low", "google_cloud_run_v2_service", "Cloud Run service accepts traffic from anywhere", "The service is reachable from the internet.",
      "Set ingress = INGRESS_TRAFFIC_INTERNAL_ONLY.", Eq("ingress", "INGRESS_TRAFFIC_ALL", "INGRESS_TRAFFIC_INTERNAL_ONLY"))
    e("logging-bucket-short-retention", "low", "google_logging_project_bucket_config", "Log bucket keeps logs under a year", "Short retention limits investigations.",
      "Set retention_days to 365 or more.", Lt("retention_days", 365, 30))
    e("spanner-no-cmek", "low", "google_spanner_database", "Spanner database has no customer managed key", "Data uses a Google-managed key.",
      "Add encryption_config.", Absent("encryption_config[]", {"kms_key_name": "projects/p/keys/k"}))
    e("redis-no-transit-encryption", "medium", "google_redis_instance", "Memorystore has no in-transit encryption", "Traffic can be read on the network.",
      "Set transit_encryption_mode = SERVER_AUTHENTICATION.", NotIn("transit_encryption_mode", ["SERVER_AUTHENTICATION"], "DISABLED", absent_fails=True))
    e("redis-no-auth", "medium", "google_redis_instance", "Memorystore has no authentication", "Anyone who can connect can read data.",
      "Set auth_enabled = true.", NotTrue("auth_enabled"))
    e("dataproc-public-ip", "medium", "google_dataproc_cluster", "Dataproc nodes have public IPs", "Nodes are reachable from the internet.",
      "Set internal_ip_only = true.", NotTrue("cluster_config[].gce_cluster_config[].internal_ip_only"))
    e("notebook-public-ip", "medium", "google_notebooks_instance", "Notebook has a public IP", "The notebook is reachable from the internet.",
      "Set no_public_ip = true.", NotTrue("no_public_ip"))
    e("notebook-proxy-access", "low", "google_notebooks_instance", "Notebook allows proxy access", "The notebook is reachable through the Google proxy.",
      "Set no_proxy_access = true.", NotTrue("no_proxy_access"))
    e("composer-public-environment", "medium", "google_composer_environment", "Composer environment is not private", "Workers get public IPs.",
      "Add private_environment_config.", Absent("config[].private_environment_config[]", {"enable_private_endpoint": True}))
    e("filestore-no-cmek", "low", "google_filestore_instance", "Filestore instance has no customer managed key", "Data uses a Google-managed key.",
      "Set kms_key_name.", Absent("kms_key_name", "projects/p/keys/k"))
