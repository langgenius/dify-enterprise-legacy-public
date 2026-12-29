import type { TFunction } from 'i18next'

const permissionLabelAliases: Record<string, string> = {
  'app.can_preview': 'app.acl.preview',
  'app.create': 'app.create_and_management',
  'app.preview': 'app.acl.preview',
  'credential.add': 'credential.create',
  'dataset.can_preview': 'dataset.acl.preview',
  'dataset.create': 'dataset.create_and_management',
  'dataset.preview': 'dataset.acl.preview',
  'plugin.auto_update': 'plugin.plugin_preferences',
}

export function getPermissionLabel(t: TFunction, key: string, fallback = key) {
  return t(`permissionLabels.${permissionLabelAliases[key] ?? key}`, {
    ns: 'rbac',
    defaultValue: fallback,
  })
}
