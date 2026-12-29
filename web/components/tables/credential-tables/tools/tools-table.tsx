'use client'

import { useTranslation } from 'react-i18next'
import { useCredentialStore } from '../credential-store'
import { CredentialGroupTable } from '../credential-group-table'
import type { CredentialGroupTableProps } from '../credential-group-table'
import PluginAvatar from '../../../base/plugin-avatar'

export function CredentialToolsTable(props: Omit<CredentialGroupTableProps, 'renderCountLabel' | 'onAddCredential' | 'renderPlugin'>) {
  const { t } = useTranslation()
  const setShowAddCredentialDialog = useCredentialStore(s => s.setShowAddCredentialDialog)
  const setAddCredentialDefaultValues = useCredentialStore(s => s.setAddCredentialDefaultValues)
  return <CredentialGroupTable
    {...props}
    renderCountLabel={count => t('toolsFound', {
      ns: 'credentials',
      count,
    })}
    renderPlugin={group => <>
      <PluginAvatar plugin={{
        name: group.pluginName,
        icon: group.pluginIcon,
      }} />
      <div>{group.pluginName || group.pluginId}</div>
    </>}
    showHorizontalScrollBar
    onAddCredential={(group) => {
      setAddCredentialDefaultValues?.({ ...group })
      setShowAddCredentialDialog?.(true)
    }}
  />
}
