export type DeepRequired<T> = {
  [P in keyof T]-?: T[P] extends object ? DeepRequired<T[P]> : NonNullable<T[P]>;
}

export type PluginFromMarketplace = {
  plugin_id: string;
  plugin_icon: string;
  name: string;
  author: string;
  category: string;
  icon?: string;
  version: string;
  type: 'MODEL' | 'TOOL';
  label: Record<string, string>;
  description?: Record<string, string>;
  verification: {
    authorized_category: string;
  };
}
export type PluginFromLocal = Omit<PluginFromMarketplace, 'plugin_id'> & {
  pluginUniqueIdentifier: string;
}
export type PluginVersionFromMarketplace = {
  version: string;
  checksum: string;
  status: 'active'
}

export enum DatasetAttr {
  API_PREFIX = 'api_prefix',
  RELEASE_VERSION = 'release_version',
  AUDIT_LOG_MAX_SEARCH_INTERVAL = 'audit_log_max_search_interval',
  MARKETPLACE_API_PREFIX = 'marketplace_api_prefix',
  MARKETPLACE_ENABLED = 'marketplace_enabled',
  RESOURCE_GROUP_ENABLED = 'resource_group_enabled',
  RBAC_ENABLED = 'rbac_enabled',
}

export enum TaskStatus {
  running = 'running',
  failed = 'failed',
}
