"""Azure Terraform rules (azurerm), written from Microsoft documentation and
the CIS Microsoft Azure Foundations Benchmark topics. Original text."""
from lib import Block
from tf import *

CL = "azure"


def e(*a, **k):
    emit(CL, *a, **k)


WEB = ["azurerm_linux_web_app", "azurerm_windows_web_app", "azurerm_linux_function_app",
       "azurerm_windows_function_app", "azurerm_app_service", "azurerm_function_app"]


def nsg_custom(slug, sev, title, why, fix, port):
    """NSG rules (standalone resource and inline block) open to the internet on a port."""
    src_ok = '{"*", "0.0.0.0/0", "Internet", "any", "<nw>/0"}'
    if port is None:
        port_expr = '\tr.destination_port_range == "*"\n'
        port_expr_list = '\t"*" in {x | some x in r.destination_port_ranges}\n'
    else:
        port_expr = f'\tr.destination_port_range in {{"{port}", "*"}}\n'
        port_expr_list = f'\tsome pr in r.destination_port_ranges\n\tpr in {{"{port}", "*"}}\n'
    body = f'''
open_source(r) if r.source_address_prefix in {src_ok}

open_source(r) if {{
	some s in r.source_address_prefixes
	s in {src_ok}
}}

open_port(r) if {{
{port_expr.rstrip()}
}}

open_port(r) if {{
{port_expr_list.rstrip()}
}}

deny contains res if {{
	input.type == "azurerm_network_security_rule"
	r := input.attributes
	r.direction == "Inbound"
	r.access == "Allow"
	open_source(r)
	open_port(r)
	res := {{"msg": sprintf("%s: {title}", [input.address])}}
}}

deny contains res if {{
	input.type == "azurerm_network_security_group"
	some r in input.attributes.security_rule
	r.direction == "Inbound"
	r.access == "Allow"
	open_source(r)
	open_port(r)
	res := {{"msg": sprintf("%s: {title}", [input.address])}}
}}
'''
    pr = f'"{port}"' if port else '"*"'
    fail = (f'resource "azurerm_network_security_rule" "main" {{\n  direction                  = "Inbound"\n  access                     = "Allow"\n'
            f'  protocol                   = "Tcp"\n  source_address_prefix      = "*"\n  destination_port_range     = {pr}\n}}\n')
    ok = (f'resource "azurerm_network_security_rule" "main" {{\n  direction                  = "Inbound"\n  access                     = "Allow"\n'
          f'  protocol                   = "Tcp"\n  source_address_prefix      = "10.0.0.0/8"\n  destination_port_range     = {pr}\n}}\n')
    emit_custom(CL, slug, sev, title, why, fix, body, fail, ok)


def fw_open(slug, rtype, label, sev="high"):
    e(slug, sev, rtype, f"{label} firewall rule allows all addresses", "The server is reachable from the whole internet.",
      "Restrict the start and end addresses to known ranges.",
      Eq("end_ip_address", "255.255.255.255", "10.0.0.20"), when=[("start_ip_address", ["0.0.0.0"])])


def run():
    # ---- storage ----
    e("storage-https-not-enforced", "high", "azurerm_storage_account", "Storage account allows plain HTTP",
      "Requests can be sent without TLS.", "Set https_traffic_only_enabled = true.", Eq("https_traffic_only_enabled", False, True))
    e("storage-https-not-enforced-legacy", "high", "azurerm_storage_account", "Storage account allows plain HTTP (provider 3 attribute)",
      "Requests can be sent without TLS.", "Set enable_https_traffic_only = true.", Eq("enable_https_traffic_only", False, True))
    e("storage-old-tls", "medium", "azurerm_storage_account", "Storage account allows TLS older than 1.2",
      "Old protocol versions have known weaknesses.", "Set min_tls_version = TLS1_2.", NotIn("min_tls_version", ["TLS1_2"], "TLS1_0"))
    e("storage-public-blobs-allowed", "high", "azurerm_storage_account", "Storage account allows public blob access",
      "Containers can be made public.", "Set allow_nested_items_to_be_public = false.", NotFalse("allow_nested_items_to_be_public"))
    e("storage-public-network", "medium", "azurerm_storage_account", "Storage account is reachable from the public network",
      "The account accepts traffic from the internet.", "Set public_network_access_enabled = false.", IsTrue("public_network_access_enabled"))
    e("storage-network-default-allow", "high", "azurerm_storage_account", "Storage account network rules allow by default",
      "Traffic from any network is accepted.", "Set network_rules.default_action = Deny.", Eq("network_rules[].default_action", "Allow", "Deny"))
    e("storage-rules-default-allow", "high", "azurerm_storage_account_network_rules", "Storage network rules allow by default",
      "Traffic from any network is accepted.", "Set default_action = Deny.", Eq("default_action", "Allow", "Deny"))
    e("storage-no-infrastructure-encryption", "low", "azurerm_storage_account", "Storage account has no infrastructure encryption",
      "Data is encrypted once instead of twice.", "Set infrastructure_encryption_enabled = true.", NotTrue("infrastructure_encryption_enabled"))
    e("storage-no-blob-versioning", "low", "azurerm_storage_account", "Storage blob versioning is off",
      "Overwritten blobs cannot be recovered.", "Set blob_properties.versioning_enabled = true.", NotTrue("blob_properties[].versioning_enabled"))
    e("storage-no-blob-soft-delete", "low", "azurerm_storage_account", "Storage blob soft delete is off",
      "Deleted blobs cannot be recovered.", "Add blob_properties.delete_retention_policy.",
      Absent("blob_properties[].delete_retention_policy[]", {"days": 7}))
    e("storage-cross-tenant-replication", "low", "azurerm_storage_account", "Storage account allows cross-tenant replication",
      "Data can be copied to other tenants.", "Set cross_tenant_replication_enabled = false.", NotFalse("cross_tenant_replication_enabled"))
    e("storage-container-public", "high", "azurerm_storage_container", "Storage container is public",
      "Anyone can read the blobs.", "Set container_access_type = private.", Eq("container_access_type", ["blob", "container"], "private"))
    # ---- key vault ----
    e("keyvault-no-purge-protection", "medium", "azurerm_key_vault", "Key Vault has no purge protection",
      "Deleted keys and secrets can be purged.", "Set purge_protection_enabled = true.", NotTrue("purge_protection_enabled"))
    e("keyvault-network-default-allow", "medium", "azurerm_key_vault", "Key Vault network rules allow by default",
      "Traffic from any network is accepted.", "Set network_acls.default_action = Deny.", Eq("network_acls[].default_action", "Allow", "Deny"))
    e("keyvault-no-network-acls", "low", "azurerm_key_vault", "Key Vault has no network rules",
      "Traffic from any network is accepted.", "Add network_acls.", Absent("network_acls[]", {"default_action": "Deny", "bypass": "AzureServices"}))
    e("keyvault-key-no-expiry", "low", "azurerm_key_vault_key", "Key Vault key has no expiry date",
      "Keys without expiry are never rotated.", "Set expiration_date.", Absent("expiration_date", "2030-01-01T00:00:00Z"))
    e("keyvault-secret-no-expiry", "low", "azurerm_key_vault_secret", "Key Vault secret has no expiry date",
      "Secrets without expiry are never rotated.", "Set expiration_date.", Absent("expiration_date", "2030-01-01T00:00:00Z"))
    e("keyvault-secret-no-content-type", "info", "azurerm_key_vault_secret", "Key Vault secret has no content type",
      "A content type tells consumers how to use the value.", "Set content_type.", Absent("content_type", "password"))
    # ---- SQL ----
    e("mssql-old-tls", "medium", "azurerm_mssql_server", "SQL server allows TLS older than 1.2",
      "Old protocol versions have known weaknesses.", "Set minimum_tls_version = 1.2.", NotIn("minimum_tls_version", ["1.2"], "1.0", absent_fails=True))
    e("mssql-public-network", "medium", "azurerm_mssql_server", "SQL server is reachable from the public network",
      "The server accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("mssql-no-ad-admin", "low", "azurerm_mssql_server", "SQL server has no Azure AD administrator",
      "Password-only administration is harder to audit.", "Add azuread_administrator.",
      Absent("azuread_administrator[]", {"login_username": "admins"}))
    fw_open("mssql-firewall-open", "azurerm_mssql_firewall_rule", "SQL server")
    e("mssql-database-tde-off", "high", "azurerm_mssql_database", "SQL database transparent encryption is off",
      "Data files are stored unencrypted.", "Set transparent_data_encryption_enabled = true.", Eq("transparent_data_encryption_enabled", False, True))
    e("mssql-alert-policy-disabled", "medium", "azurerm_mssql_server_security_alert_policy", "SQL threat detection is disabled",
      "Anomalous activity is not reported.", "Set state = Enabled.", Eq("state", "Disabled", "Enabled"))
    e("mssql-alert-short-retention", "low", "azurerm_mssql_server_security_alert_policy", "SQL threat detection keeps logs under 90 days",
      "Short retention limits investigations.", "Set retention_days to 90 or more.", Lt("retention_days", 90, 30))
    e("mssql-alert-no-admin-email", "low", "azurerm_mssql_server_security_alert_policy", "SQL threat detection does not email admins",
      "Alerts may go unnoticed.", "Set email_account_admins = true.", Eq("email_account_admins", False, True))
    e("mssql-audit-short-retention", "low", "azurerm_mssql_server_extended_auditing_policy", "SQL audit logs are kept under 90 days",
      "Short retention limits investigations.", "Set retention_in_days to 90 or more.", Lt("retention_in_days", 90, 30))
    e("mssql-managed-instance-public-endpoint", "high", "azurerm_mssql_managed_instance", "SQL managed instance has a public endpoint",
      "The instance is reachable from the internet.", "Set public_data_endpoint_enabled = false.", IsTrue("public_data_endpoint_enabled"))
    e("mssql-managed-instance-old-tls", "medium", "azurerm_mssql_managed_instance", "SQL managed instance allows TLS older than 1.2",
      "Old protocol versions have known weaknesses.", "Set minimum_tls_version = 1.2.", NotIn("minimum_tls_version", ["1.2"], "1.0"))
    # ---- PostgreSQL / MySQL / MariaDB ----
    for kind, label in [("postgresql", "PostgreSQL"), ("mysql", "MySQL")]:
        t = f"azurerm_{kind}_server"
        e(f"{kind}-ssl-not-enforced", "high", t, f"{label} server does not enforce SSL", "Connections can be made without TLS.",
          "Set ssl_enforcement_enabled = true.", NotTrue("ssl_enforcement_enabled"))
        e(f"{kind}-old-tls", "medium", t, f"{label} server allows TLS older than 1.2", "Old protocol versions have known weaknesses.",
          "Set ssl_minimal_tls_version_enforced = TLS1_2.", NotIn("ssl_minimal_tls_version_enforced", ["TLS1_2"], "TLS1_0", absent_fails=True))
        e(f"{kind}-public-network", "medium", t, f"{label} server is reachable from the public network", "The server accepts traffic from the internet.",
          "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
        e(f"{kind}-no-geo-backup", "low", t, f"{label} server has no geo-redundant backup", "A regional outage can lose backups.",
          "Set geo_redundant_backup_enabled = true.", NotTrue("geo_redundant_backup_enabled"))
        e(f"{kind}-no-infrastructure-encryption", "low", t, f"{label} server has no infrastructure encryption", "Data is encrypted once instead of twice.",
          "Set infrastructure_encryption_enabled = true.", NotTrue("infrastructure_encryption_enabled"))
        fw_open(f"{kind}-firewall-open", f"azurerm_{kind}_firewall_rule", label)
    for name, nm in [("log_checkpoints", "log_checkpoints"), ("log_connections", "log_connections"),
                     ("log_disconnections", "log_disconnections"), ("connection_throttling", "connection_throttling")]:
        e(f"postgresql-{name.replace('_', '-')}-off", "low", "azurerm_postgresql_configuration", f"PostgreSQL {nm} is off",
          "Connection and checkpoint activity is not logged.", f"Set {nm} to on.", Eq("value", "off", "on"), when=[("name", [name])])
    e("mariadb-ssl-not-enforced", "high", "azurerm_mariadb_server", "MariaDB server does not enforce SSL", "Connections can be made without TLS.",
      "Set ssl_enforcement_enabled = true.", NotTrue("ssl_enforcement_enabled"))
    e("mariadb-public-network", "medium", "azurerm_mariadb_server", "MariaDB server is reachable from the public network",
      "The server accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    # ---- VMs & disks ----
    e("vm-linux-password-auth", "high", "azurerm_linux_virtual_machine", "Linux VM allows password authentication",
      "Passwords can be guessed.", "Set disable_password_authentication = true.", Eq("disable_password_authentication", False, True))
    e("vm-legacy-linux-password-auth", "high", "azurerm_virtual_machine", "Linux VM allows password authentication",
      "Passwords can be guessed.", "Set disable_password_authentication = true.",
      Eq("os_profile_linux_config[].disable_password_authentication", False, True))
    e("vmss-linux-password-auth", "high", "azurerm_linux_virtual_machine_scale_set", "Linux scale set allows password authentication",
      "Passwords can be guessed.", "Set disable_password_authentication = true.", Eq("disable_password_authentication", False, True))
    e("vm-no-host-encryption", "low", ["azurerm_linux_virtual_machine", "azurerm_windows_virtual_machine"], "VM has no encryption at host",
      "Temp disks and caches are not encrypted.", "Set encryption_at_host_enabled = true.", NotTrue("encryption_at_host_enabled"))
    e("vm-custom-data-secret", "high", ["azurerm_linux_virtual_machine", "azurerm_windows_virtual_machine"], "VM custom data holds a credential",
      "Custom data is readable from inside the VM and from the API.", "Use Key Vault references.",
      Re("custom_data", r"(?i)(password|secret|token)\s*=\s*\S+", "password=hunter2", "echo hello"))
    e("disk-no-encryption-set", "low", "azurerm_managed_disk", "Managed disk has no disk encryption set",
      "The disk uses a platform key.", "Set disk_encryption_set_id.", Absent("disk_encryption_set_id", "/subscriptions/x/des"))
    e("disk-public-access", "medium", "azurerm_managed_disk", "Managed disk allows access from all networks",
      "The disk can be exported over the internet.", "Set network_access_policy = DenyAll or AllowPrivate.",
      Eq("network_access_policy", "AllowAll", "DenyAll"))
    e("disk-encryption-disabled", "high", "azurerm_managed_disk", "Managed disk encryption settings are disabled",
      "Data on the disk is not encrypted by the disk encryption service.", "Set encryption_settings.enabled = true.",
      Eq("encryption_settings[].enabled", False, True))
    e("nic-ip-forwarding", "low", "azurerm_network_interface", "Network interface forwards IP traffic",
      "The VM can route traffic between networks.", "Set ip_forwarding_enabled = false.", Eq("ip_forwarding_enabled", True, False))
    # ---- network ----
    nsg_custom("nsg-ssh-open", "high", "NSG allows SSH from the internet", "The management port is exposed to attackers.",
               "Limit the source to trusted addresses.", "22")
    nsg_custom("nsg-rdp-open", "high", "NSG allows RDP from the internet", "The management port is exposed to attackers.",
               "Limit the source to trusted addresses.", "3389")
    nsg_custom("nsg-all-ports-open", "high", "NSG allows all ports from the internet", "Every service on the subnet is exposed.",
               "Limit the source and the ports.", None)
    e("flow-log-short-retention", "low", "azurerm_network_watcher_flow_log", "Flow logs are kept under 90 days",
      "Short retention limits investigations.", "Set retention_policy.days to 90 or more.", Lt("retention_policy[].days", 90, 30))
    e("flow-log-retention-disabled", "low", "azurerm_network_watcher_flow_log", "Flow log retention is disabled",
      "Logs are kept forever or deleted without policy.", "Set retention_policy.enabled = true.", NotTrue("retention_policy[].enabled"))
    e("appgw-waf-disabled", "medium", "azurerm_application_gateway", "Application Gateway has no active WAF",
      "Requests are not filtered.", "Set waf_configuration.enabled = true.", NotTrue("waf_configuration[].enabled"))
    e("appgw-old-tls", "medium", "azurerm_application_gateway", "Application Gateway allows TLS older than 1.2",
      "Old protocol versions have known weaknesses.", "Set ssl_policy.min_protocol_version = TLSv1_2.",
      Eq("ssl_policy[].min_protocol_version", ["TLSv1_0", "TLSv1_1"], "TLSv1_2"))
    e("frontdoor-waf-disabled", "medium", "azurerm_frontdoor_firewall_policy", "Front Door WAF policy is disabled",
      "Requests are not filtered.", "Set enabled = true.", Eq("enabled", False, True))
    e("frontdoor-waf-detection-only", "low", "azurerm_frontdoor_firewall_policy", "Front Door WAF only detects",
      "Attacks are logged but not blocked.", "Set mode = Prevention.", Eq("mode", "Detection", "Prevention"))
    e("cdn-http-allowed", "medium", "azurerm_cdn_endpoint", "CDN endpoint allows plain HTTP", "Content can be fetched without TLS.",
      "Set is_http_allowed = false.", IsTrue("is_http_allowed"))
    # ---- app services ----
    e("webapp-https-only-off", "high", WEB, "App is not HTTPS only", "Requests can be sent without TLS.",
      "Set https_only = true.", NotTrue("https_only"))
    e("webapp-old-tls-legacy", "medium", ["azurerm_app_service"], "App service allows TLS older than 1.2",
      "Old protocol versions have known weaknesses.", "Set site_config.min_tls_version = 1.2.", Eq("site_config[].min_tls_version", ["1.0", "1.1"], "1.2"))
    e("webapp-old-tls", "medium", ["azurerm_linux_web_app", "azurerm_windows_web_app", "azurerm_linux_function_app", "azurerm_windows_function_app"],
      "App allows TLS older than 1.2", "Old protocol versions have known weaknesses.", "Set site_config.minimum_tls_version = 1.2.",
      Eq("site_config[].minimum_tls_version", ["1.0", "1.1"], "1.2"))
    e("webapp-ftps-allowed", "medium", WEB, "App allows plain FTP", "Credentials and files travel unencrypted.",
      "Set site_config.ftps_state = FtpsOnly or Disabled.", Eq("site_config[].ftps_state", "AllAllowed", "FtpsOnly"))
    e("webapp-remote-debugging", "medium", WEB, "App has remote debugging enabled", "A debugger port is exposed.",
      "Set site_config.remote_debugging_enabled = false.", IsTrue("site_config[].remote_debugging_enabled"))
    e("webapp-no-http2", "low", WEB, "App does not use HTTP/2", "HTTP/2 improves performance and limits some attacks.",
      "Set site_config.http2_enabled = true.", NotTrue("site_config[].http2_enabled"))
    e("webapp-no-client-cert", "low", ["azurerm_linux_web_app", "azurerm_windows_web_app"], "App does not require client certificates",
      "Clients are not authenticated by certificate.", "Set client_certificate_enabled = true.", NotTrue("client_certificate_enabled"))
    e("webapp-no-auth", "medium", WEB, "App has no built-in authentication", "Anyone can call the app.",
      "Add auth_settings with enabled = true.", NotTrue("auth_settings[].enabled"))
    e("webapp-no-identity", "low", WEB, "App has no managed identity", "The app must keep credentials to reach other services.",
      "Add an identity block.", Absent("identity[]", {"type": "SystemAssigned"}))
    # ---- containers & kubernetes ----
    e("aks-no-rbac", "high", "azurerm_kubernetes_cluster", "AKS Kubernetes RBAC is off", "Every user has full cluster access.",
      "Set role_based_access_control_enabled = true.", Eq("role_based_access_control_enabled", False, True))
    e("aks-no-network-policy", "medium", "azurerm_kubernetes_cluster", "AKS has no network policy", "Pods can talk to every other pod.",
      "Set network_profile.network_policy.", Absent("network_profile[].network_policy", "calico"))
    e("aks-public-api", "medium", "azurerm_kubernetes_cluster", "AKS API server is public", "The API server is reachable from the internet.",
      "Set private_cluster_enabled = true.", NotTrue("private_cluster_enabled"))
    e("aks-no-authorized-ranges", "medium", "azurerm_kubernetes_cluster", "AKS API server has no authorized IP ranges",
      "Any address can reach the API server.", "Set api_server_access_profile.authorized_ip_ranges.",
      Absent("api_server_access_profile[].authorized_ip_ranges", ["10.0.0.0/8"]))
    e("aks-no-monitoring", "low", "azurerm_kubernetes_cluster", "AKS has no monitoring agent", "Cluster health and logs are not collected.",
      "Add oms_agent.", Absent("oms_agent[]", {"log_analytics_workspace_id": "/subscriptions/x/law"}))
    e("aks-no-azure-policy", "low", "azurerm_kubernetes_cluster", "AKS has no Azure Policy add-on", "Admission policies cannot be enforced.",
      "Set azure_policy_enabled = true.", NotTrue("azure_policy_enabled"))
    e("aks-local-accounts", "low", "azurerm_kubernetes_cluster", "AKS allows local accounts", "Local admin credentials bypass Azure AD.",
      "Set local_account_disabled = true.", NotTrue("local_account_disabled"))
    e("acr-admin-enabled", "medium", "azurerm_container_registry", "Container registry admin user is enabled",
      "A shared admin credential cannot be traced to a person.", "Set admin_enabled = false.", IsTrue("admin_enabled"))
    e("acr-public-network", "low", "azurerm_container_registry", "Container registry is reachable from the public network",
      "The registry accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("acr-anonymous-pull", "high", "azurerm_container_registry", "Container registry allows anonymous pull",
      "Anyone can download images.", "Set anonymous_pull_enabled = false.", IsTrue("anonymous_pull_enabled"))
    e("container-group-public-ip", "medium", "azurerm_container_group", "Container group has a public IP",
      "The containers are reachable from the internet.", "Set ip_address_type = Private.", Eq("ip_address_type", "Public", "Private"))
    e("container-app-insecure-ingress", "medium", "azurerm_container_app", "Container app allows insecure ingress",
      "Requests can be sent without TLS.", "Set ingress.allow_insecure_connections = false.", IsTrue("ingress[].allow_insecure_connections"))
    # ---- data services ----
    e("cosmosdb-public-network", "medium", "azurerm_cosmosdb_account", "Cosmos DB is reachable from the public network",
      "The account accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("cosmosdb-no-vnet-filter", "medium", "azurerm_cosmosdb_account", "Cosmos DB has no virtual network filter",
      "Any network can connect.", "Set is_virtual_network_filter_enabled = true.", NotTrue("is_virtual_network_filter_enabled"))
    e("cosmosdb-key-auth", "low", "azurerm_cosmosdb_account", "Cosmos DB allows key authentication", "Account keys are long-lived shared secrets.",
      "Set local_authentication_disabled = true.", NotTrue("local_authentication_disabled"))
    e("cosmosdb-no-cmk", "low", "azurerm_cosmosdb_account", "Cosmos DB has no customer managed key", "Data uses a platform key.",
      "Set key_vault_key_id.", Absent("key_vault_key_id", "https://v.vault.azure.net/keys/k"))
    e("redis-non-ssl-port", "high", "azurerm_redis_cache", "Redis allows the non-TLS port", "Traffic can be read on the network.",
      "Set non_ssl_port_enabled = false.", Eq("non_ssl_port_enabled", True, False))
    e("redis-non-ssl-port-legacy", "high", "azurerm_redis_cache", "Redis allows the non-TLS port (provider 3 attribute)",
      "Traffic can be read on the network.", "Set enable_non_ssl_port = false.", IsTrue("enable_non_ssl_port"))
    e("redis-old-tls", "medium", "azurerm_redis_cache", "Redis allows TLS older than 1.2", "Old protocol versions have known weaknesses.",
      "Set minimum_tls_version = 1.2.", NotIn("minimum_tls_version", ["1.2"], "1.0"))
    e("redis-public-network", "medium", "azurerm_redis_cache", "Redis is reachable from the public network", "The cache accepts traffic from the internet.",
      "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("redis-no-authentication", "high", "azurerm_redis_cache", "Redis authentication is disabled", "Anyone who can connect can read data.",
      "Remove enable_authentication = false.", Eq("redis_configuration[].enable_authentication", False, True))
    fw_open("redis-firewall-open", "azurerm_redis_firewall_rule", "Redis")
    e("servicebus-old-tls", "medium", "azurerm_servicebus_namespace", "Service Bus allows TLS older than 1.2", "Old protocol versions have known weaknesses.",
      "Set minimum_tls_version = 1.2.", NotIn("minimum_tls_version", ["1.2"], "1.0"))
    e("servicebus-public-network", "low", "azurerm_servicebus_namespace", "Service Bus is reachable from the public network",
      "The namespace accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("eventhub-public-network", "low", "azurerm_eventhub_namespace", "Event Hubs is reachable from the public network",
      "The namespace accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("eventgrid-public-network", "low", ["azurerm_eventgrid_topic", "azurerm_eventgrid_domain"], "Event Grid is reachable from the public network",
      "The endpoint accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("synapse-no-managed-vnet", "low", "azurerm_synapse_workspace", "Synapse workspace has no managed virtual network",
      "Outbound traffic is not restricted.", "Set managed_virtual_network_enabled = true.", NotTrue("managed_virtual_network_enabled"))
    fw_open("synapse-firewall-open", "azurerm_synapse_firewall_rule", "Synapse")
    e("datalake-store-unencrypted", "medium", "azurerm_data_lake_store", "Data Lake Store encryption is disabled",
      "Data at rest is not encrypted.", "Set encryption_state = Enabled.", Eq("encryption_state", "Disabled", "Enabled"))
    e("cognitive-public-network", "low", "azurerm_cognitive_account", "Cognitive account is reachable from the public network",
      "The endpoint accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("cognitive-network-default-allow", "low", "azurerm_cognitive_account", "Cognitive account network rules allow by default",
      "Traffic from any network is accepted.", "Set network_acls.default_action = Deny.", Eq("network_acls[].default_action", "Allow", "Deny"))
    e("search-public-network", "low", "azurerm_search_service", "Search service is reachable from the public network",
      "The endpoint accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("search-key-auth", "low", "azurerm_search_service", "Search service allows key authentication", "API keys are long-lived shared secrets.",
      "Set local_authentication_enabled = false.", Eq("local_authentication_enabled", True, False))
    e("apim-api-http", "medium", "azurerm_api_management_api", "API allows plain HTTP", "Calls can be made without TLS.",
      "Use only the https protocol.", Eq("protocols[*]", "http", "https"))
    e("kusto-no-disk-encryption", "medium", "azurerm_kusto_cluster", "Kusto cluster disk encryption is off", "Data at rest is not encrypted.",
      "Set disk_encryption_enabled = true.", NotTrue("disk_encryption_enabled"))
    e("kusto-no-double-encryption", "low", "azurerm_kusto_cluster", "Kusto cluster has no double encryption", "Data is encrypted once.",
      "Set double_encryption_enabled = true.", NotTrue("double_encryption_enabled"))
    e("datafactory-public-network", "low", "azurerm_data_factory", "Data Factory is reachable from the public network",
      "The factory accepts traffic from the internet.", "Set public_network_enabled = false.", NotFalse("public_network_enabled"))
    e("databricks-public-network", "low", "azurerm_databricks_workspace", "Databricks workspace is reachable from the public network",
      "The workspace accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("databricks-no-cmk", "low", "azurerm_databricks_workspace", "Databricks workspace has no customer managed key",
      "Notebook data uses a platform key.", "Set customer_managed_key_enabled = true.", NotTrue("customer_managed_key_enabled"))
    e("ml-workspace-public-network", "low", "azurerm_machine_learning_workspace", "ML workspace is reachable from the public network",
      "The workspace accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    e("batch-public-network", "low", "azurerm_batch_account", "Batch account is reachable from the public network",
      "The account accepts traffic from the internet.", "Set public_network_access_enabled = false.", NotFalse("public_network_access_enabled"))
    # ---- monitoring & governance ----
    e("monitor-log-profile-short-retention", "low", "azurerm_monitor_log_profile", "Activity log profile keeps logs under a year",
      "Short retention limits investigations.", "Set retention_policy.days to 365 or more.", Lt("retention_policy[].days", 365, 90))
    e("monitor-log-profile-retention-off", "low", "azurerm_monitor_log_profile", "Activity log profile retention is disabled",
      "Logs are kept forever or deleted without policy.", "Set retention_policy.enabled = true.", NotTrue("retention_policy[].enabled"))
    e("loganalytics-short-retention", "low", "azurerm_log_analytics_workspace", "Log Analytics keeps logs under 90 days",
      "Short retention limits investigations.", "Set retention_in_days to 90 or more.", Lt("retention_in_days", 90, 30))
    e("appinsights-ip-masking-off", "low", "azurerm_application_insights", "Application Insights stores client IP addresses",
      "Client IPs are personal data.", "Set disable_ip_masking = false.", IsTrue("disable_ip_masking"))
    e("securitycenter-no-alert-notifications", "low", "azurerm_security_center_contact", "Security contact gets no alert notifications",
      "Alerts may go unnoticed.", "Set alert_notifications = true.", NotTrue("alert_notifications"))
    e("securitycenter-no-admin-alerts", "low", "azurerm_security_center_contact", "Security alerts do not reach subscription admins",
      "Alerts may go unnoticed.", "Set alerts_to_admins = true.", NotTrue("alerts_to_admins"))
    e("securitycenter-free-tier", "medium", "azurerm_security_center_subscription_pricing", "Defender plan uses the free tier",
      "Threat protection is not active.", "Set tier = Standard.", Eq("tier", "Free", "Standard"))
    e("securitycenter-no-auto-provisioning", "low", "azurerm_security_center_auto_provisioning", "Defender agent auto provisioning is off",
      "New VMs are not monitored.", "Set auto_provision = On.", Eq("auto_provision", "Off", "On"))
    e("role-definition-wildcard-action", "high", "azurerm_role_definition", "Custom role allows all actions",
      "The role grants every permission in its scope.", "List the actions the role needs.", Eq("permissions[].actions[*]", "*", "Microsoft.Storage/storageAccounts/read"))
    e("automation-variable-not-encrypted", "medium",
      ["azurerm_automation_variable_string", "azurerm_automation_variable_int", "azurerm_automation_variable_bool", "azurerm_automation_variable_datetime"],
      "Automation variable is not encrypted", "The value is stored in plain text.", "Set encrypted = true.", NotTrue("encrypted"))
