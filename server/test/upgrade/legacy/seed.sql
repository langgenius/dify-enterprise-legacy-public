INSERT INTO licenses (id, cluster_id, license) VALUES (71, 'upgrade-cluster', 'legacy-license-preserved');
INSERT INTO member_groups (id, name, sort_order, created_at, updated_at)
VALUES ('10000000-0000-0000-0000-000000000001', 'upgrade-group', 37, '2024-01-02 03:04:05', '2024-02-03 04:05:06');
INSERT INTO member_group_joins (id, member_group_id, account_id, created_at, updated_at)
VALUES ('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000001', '30000000-0000-0000-0000-000000000001', '2024-01-02 03:04:05', '2024-02-03 04:05:06');
INSERT INTO sys_settings (id, value, last_updated_by, created_at, updated_at, KEY_COLUMN)
VALUES ('40000000-0000-0000-0000-000000000001', 'legacy-value-preserved', '30000000-0000-0000-0000-000000000001', '2024-01-02 03:04:05', '2024-02-03 04:05:06', 'upgrade-setting');
