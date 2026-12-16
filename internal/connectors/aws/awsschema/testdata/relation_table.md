# AWS relation table (59 rows): # | name | From | To | Direction | Confidence (E extracted, I inferred) | justification.
# Checked by TestRelationTableMatchesDesign against Declaration().

| 1 | `aws_member_of` | `aws_account` | `organizations:organization` | Reverse | E | The account is contained in the organization; an organization change impacts the account. |
| 2 | `aws_child_of` | `aws_account`, `organizations:ou` | `organizations:ou`, `organizations:root` | Reverse | E | The child sits under its parent in the hierarchy; a parent change impacts the child. |
| 3 | `aws_scp_attached` | `aws_account`, `organizations:ou`, `organizations:root` | `organizations:scp` | Reverse | E | The target depends on the SCP that governs it; a change to the SCP impacts the target. Not an identity policy attachment. |
| 4 | `aws_in_vpc` | `ec2:subnet`, `ec2:security-group`, `ec2:route-table`, `ec2:network-acl`, `ec2:vpc-endpoint` | `ec2:vpc` | Reverse | E | The resource is contained in the VPC. Containment alone gives no capability. |
| 5 | `aws_in_subnet` | `ec2:eni` | `ec2:subnet` | Reverse | E | The ENI is contained in the subnet. |
| 6 | `aws_has_eni` | any compute | `ec2:eni` | Reverse | E | The workload depends on its ENI for connectivity; ENI failure impacts the workload. Reach through the ENI is walked by netreach. |
| 7 | `aws_member_of_sg` | `ec2:eni` | `ec2:security-group` | Reverse | E | The ENI depends on its security group for filtering; a rule change impacts the ENI. |
| 8 | `aws_routes_to` | `ec2:route-table` | `ec2:internet-gateway`, `ec2:nat-gateway`, `ec2:transit-gateway`, `ec2:vpc-peering`, `ec2:vpc-endpoint`, `ec2:eni`, `ec2:vpc` | Forward | E | A route gives traffic a path to its target, so the route table gives reach over the target. Evidence lists destination CIDRs. |
| 9 | `aws_route_of` | `ec2:route` | `ec2:route-table` | Reverse | E | The route is contained in its route table. |
| 10 | `aws_associated_subnet` | `ec2:route-table`, `ec2:network-acl` | `ec2:subnet` | Forward | E | Failure or change of the table or ACL changes the subnet's routing or filtering. Direction fixed by Req 9.7. |
| 11 | `aws_attached_igw` | `ec2:internet-gateway` | `ec2:vpc` | Forward | E | Failure or compromise of the gateway changes the VPC's internet exposure. Not `attached_to`. |
| 12 | `aws_nat_in_subnet` | `ec2:nat-gateway` | `ec2:subnet` | Reverse | E | The NAT gateway is contained in the subnet. |
| 13 | `aws_peers_with` | `ec2:vpc` | `ec2:vpc` | Forward | E | A peering lets the first VPC reach the second. Emitted in both directions for an active peering. |
| 14 | `aws_tgw_attached` | `ec2:tgw-attachment` | `ec2:transit-gateway`, `ec2:vpc` | Forward | E | An attachment gives its network reach over the gateway and the attached VPC. |
| 15 | `aws_lb_forwards_to` | `elbv2:listener` | `elbv2:target-group` | Forward | E | A listener sends traffic to the target group, so an attacker at the listener reaches the targets. |
| 16 | `aws_lb_listener_of` | `elbv2:listener` | `elbv2:load-balancer` | Reverse | E | The listener belongs to its load balancer; load balancer failure impacts the listener. |
| 17 | `aws_targets` | `elbv2:target-group` | `ec2:instance`, `ec2:eni`, `lambda:function` | Forward | E | A target group sends traffic to its registered targets. |
| 18 | `aws_rule_of` | `aws_sg_rule` | `ec2:security-group` | Forward | E | The rule defines the group's filtering; a rule failure or compromise changes who reaches the group. Both criteria matched. |
| 19 | `aws_rule_peer` | `aws_sg_rule` | `aws_cidr`, `ec2:security-group` | Reverse | E | The rule depends on its peer; compromise of the peer reaches the rule's group. Impact is meaningful for ingress rules. |
| 20 | `aws_assigned_to` | `ec2:eip` | `ec2:eni`, `ec2:instance`, `ec2:nat-gateway` | Forward | E | Failure or release of the address changes the target's reachability. Not `attached_to`. |
| 21 | `aws_exposed_via` | `ec2:instance`, `elbv2:load-balancer` | `ec2:internet-gateway` | Reverse | E | The resource is reachable from the internet through the gateway; compromise of the internet side impacts the resource. Evidence and confidence per exposure result. |
| 22 | `aws_allows_ingress_from` | `ec2:security-group` | `aws_cidr`, `ec2:security-group` | Reverse | E | Derived by the lens. The group allows ingress from the peer, so peer compromise reaches the group's members. The edge points at the source, so impact flows peer to group. |
| 23 | `aws_allows_egress_to` | `ec2:security-group` | `aws_cidr`, `ec2:security-group` | Forward | E | Derived by the lens. Members of the group may open connections to the peer, so compromise of a member reaches the peer. |
| 24 | `aws_uses_image` | `ec2:instance`, `ec2:launch-template`, `ecs:task`, `lambda:function` | `ec2:image`, `image` | Reverse | E | The workload depends on its image. Joins to the core `image` kind through the digest key. |
| 25 | `aws_in_asg` | `ec2:instance` | `autoscaling:group` | Reverse | E | The instance is a member of the group. |
| 26 | `aws_launched_from` | `ec2:instance`, `autoscaling:group` | `ec2:launch-template` | Reverse | E | The resource depends on the template that defines it. |
| 27 | `aws_has_instance_profile` | `ec2:instance`, `ec2:launch-template` | `iam:instance-profile` | Forward | E | Compromise of the instance yields the profile credentials. Both criteria matched. |
| 28 | `aws_profile_has_role` | `iam:instance-profile` | `iam:role` | Forward | E | The profile hands out the role's credentials, so holding the profile gives the role's permissions. |
| 29 | `aws_task_role` | `ecs:task`, `ecs:service` | `iam:role` | Forward | E | Compromise of the task yields the task role credentials. Both criteria matched. |
| 30 | `aws_exec_role` | `ecs:task`, `ecs:service` | `iam:role` | Forward | E | The agent runs with the execution role, so compromise of the task path yields it. Both criteria matched. |
| 31 | `aws_lambda_role` | `lambda:function` | `iam:role` | Forward | E | Compromise of the function yields its execution role credentials. Both criteria matched. |
| 32 | `aws_cluster_role` | `eks:cluster`, `eks:nodegroup` | `iam:role` | Forward | E | Compromise of the cluster or node group yields the role it runs as. Both criteria matched. |
| 33 | `aws_in_cluster` | `ecs:service`, `ecs:task`, `eks:nodegroup` | `ecs:cluster`, `eks:cluster` | Reverse | E | The resource is contained in the cluster. |
| 34 | `aws_service_of` | `ecs:task` | `ecs:service` | Reverse | E | The task is owned by its service. |
| 35 | `aws_uses_layer` | `lambda:function` | `lambda:layer` | Reverse | E | The function depends on the layer code. |
| 36 | `aws_uses_subnet` | `autoscaling:group`, `eks:cluster`, `eks:nodegroup` | `ec2:subnet` | Reverse | E | The resource places its members in these subnets and depends on them. |
| 37 | `aws_in_nodegroup` | `ec2:instance` | `eks:nodegroup` | Reverse | I | The node is a member of the group. Inferred from the node group tag, not from an API link. |
| 38 | `aws_member_of_group` | `iam:user` | `iam:group` | Reverse | E | The user inherits the group's policies; a group change impacts the user. |
| 39 | `aws_attached_policy` | `iam:user`, `iam:group`, `iam:role` | `iam:policy`, `iam:inline-policy` | Reverse | E | States only that a policy is attached to an identity. It does not establish effective access; `aws_can_access` does. |
| 40 | `aws_trusts` | `iam:role` | `iam:user`, `iam:role`, `aws_account`, `iam:group` | Reverse | E | The role's trust policy names the principal; compromise of that principal can assume the role, so impact flows to the role. |
| 41 | `aws_can_assume` | `iam:user`, `iam:role`, `ec2:instance`, `lambda:function` | `iam:role` | Forward | I | The principal can obtain the role's credentials. Inferred because only the trust side is collected until analysis exists. |
| 42 | `aws_can_pass_role` | `iam:user`, `iam:role` | `iam:role` | Forward | I | The principal can hand the role to a service and so act through it. Inferred from policy text. |
| 43 | `aws_has_boundary` | `iam:user`, `iam:role` | `iam:policy` | Reverse | E | The principal's permissions depend on the boundary policy. |
| 44 | `aws_statement_of` | `aws_policy_statement` | `iam:policy`, `iam:inline-policy`, `iam:role` | Reverse | E | The statement is part of its policy or trust policy. |
| 45 | `aws_can_access` | `iam:user`, `iam:role`, `iam:group` | `aws_resource` | Forward | I | Derived by Authorization_Analysis from policies, boundaries, SCPs, and conditions. Carries Evidence and Confidence. Not produced by a collector. |
| 46 | `aws_encrypted_by` | `aws_resource` | `kms:key` | Reverse | E | The resource depends on its key for confidentiality and availability. |
| 47 | `aws_stores_in` | `rds:instance` | `rds:cluster` | Reverse | E | The instance keeps its data in the cluster storage. |
| 48 | `aws_reads_from` | `lambda:function`, `ecs:task`, `ec2:instance` | `aws_resource` | Forward | I | Compromise of the reader gives access to the data it reads. Both criteria matched. Inferred from configuration. |
| 49 | `aws_writes_to` | `lambda:function`, `ecs:task`, `ec2:instance` | `aws_resource` | Forward | I | Compromise of the writer lets an attacker alter the data. Inferred from configuration. |
| 50 | `aws_attached_volume` | `ec2:instance` | `ec2:volume` | Reverse | E | The instance depends on its volume. Not `attached_to`. |
| 51 | `aws_mounts_fs` | `ec2:instance`, `ecs:task`, `lambda:function` | `efs:file-system` | Forward | E | Compromise of the mounting workload gives access to the file system. Both criteria matched. |
| 52 | `aws_snapshot_of` | `ec2:snapshot` | `ec2:volume` | Reverse | E | The snapshot is derived from the volume. |
| 53 | `aws_alias_of` | `kms:alias` | `kms:key` | Reverse | E | The alias resolves to the key. |
| 54 | `aws_monitors` | `guardduty:detector`, `config:recorder`, `config:rule` | `aws_account`, `aws_resource` | Reverse | E | Monitoring coverage depends on the monitored subject; the subject's loss impacts the monitor's view. |
| 55 | `aws_logs_to` | `cloudtrail:trail` | `s3:bucket` | Reverse | E | The trail depends on the bucket as its log sink. |
| 56 | `aws_protects` | `wafv2:web-acl` | `elbv2:load-balancer`, `aws_resource` | Forward | E | Failure of the web ACL removes protection from the resource, giving a fault reach over it. |
| 57 | `aws_finding_affects` | `guardduty:finding`, `securityhub:finding`, `inspector2:finding` | `aws_resource` | Reverse | E | The finding exists because of the resource; loss of the resource impacts the finding. |
| 58 | `aws_record_in_zone` | `route53:record` | `route53:hosted-zone` | Reverse | E | The record is contained in its zone. |
| 59 | `aws_dns_points_to` | `route53:record` | `elbv2:load-balancer`, `ec2:eip`, `s3:bucket`, `ec2:instance` | Reverse | E | The record depends on the resource it names, so loss of the resource breaks resolution. Used only when the target is a resource identifier. |
