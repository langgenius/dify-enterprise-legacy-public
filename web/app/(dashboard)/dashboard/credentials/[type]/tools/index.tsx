'use client'
import { useCredentialStore } from '@/components/tables/credential-tables/credential-store'
import AddToolsPluginCredential from '@/components/tables/credential-tables/tools/add-tools-plugin-credential'
import { getColumns } from '@/components/tables/credential-tables/tools/columns'
import EditToolsPluginCredential from '@/components/tables/credential-tables/tools/edit-tools-plugin-credential'
import { CredentialToolsTable } from '@/components/tables/credential-tables/tools/tools-table'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useCredentialTools } from '@/services/credentials'
import { CredentialType } from '@/types/credential'
import type { PaginationState } from '@tanstack/react-table'
import { useDebounceFn } from 'ahooks'
import { X } from 'lucide-react'
import { memo, useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import ToolsCredentialPolicySetting from '@/components/tables/credential-tables/tools/tool-credential-policy-setting'

const CredentialTools = () => {
  const { t } = useTranslation()
  const [toolName, setToolName] = useState<string>('')
  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 20,
  })
  const [filterToolName, setFilterToolName] = useState<string | undefined>('')
  const showEditCredentialDialog = useCredentialStore(s => s.showEditCredentialDialog)

  const { isFetching, data } = useCredentialTools({
    search: filterToolName,
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
    reverse: false,
    type: CredentialType.CREDENTIAL_TYPE_PLUGIN,
  })

  const { run: triggerSearch } = useDebounceFn((v: { toolName?: string | undefined }) => {
    const { toolName } = v
    setFilterToolName(toolName)
  }, { wait: 500 })

  useEffect(() => {
    triggerSearch({ toolName })
  }, [toolName, triggerSearch])

  const reset = useCallback(() => {
    setToolName('')
    setPagination({
      pageIndex: 0,
      pageSize: 20,
    })
  }, [setToolName])
  const columns = getColumns().map((column) => {
    if (column.header)
      column.header = t(`table.${column.header}`, { ns: 'credentials' }) as string
    return column
  })
  return <div>
    <div className='flex items-center justify-between'>
      <div className="mb-4 flex justify-start gap-4">
        <Input placeholder={t('search.placeholder', { ns: 'credentials' })} value={toolName} onChange={e => setToolName(e.target.value)} className='w-[200px]' />
        <Button variant="outline" onClick={reset}>
          {t('reset', { ns: 'common' })}
          <X className="ml-2 h-4 w-4" color="red" />
        </Button>
      </div>
      <div className='flex shrink-0 items-center gap-x-4'>
        <ToolsCredentialPolicySetting />
        <AddToolsPluginCredential />
      </div>
    </div>
    <CredentialToolsTable
      pageIndex={pageIndex}
      pageSize={pageSize}
      setPagination={setPagination}
      columns={columns}
      loading={isFetching}
      data={data.items ?? []}
      pageCount={data.pagination?.totalPages ?? 0}
      totalCount={data.pagination?.totalCount ?? 0} />
    {showEditCredentialDialog && <EditToolsPluginCredential />}
  </div>
}

export default memo(CredentialTools)
