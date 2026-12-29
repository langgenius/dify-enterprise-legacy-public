'use client'
import { useCredentialStore } from '@/components/tables/credential-tables/credential-store'
import AddModelsPluginCredential from '@/components/tables/credential-tables/models/add-models-plugin-credential'
import { getColumns } from '@/components/tables/credential-tables/models/columns'
import EditModelsPluginCredential from '@/components/tables/credential-tables/models/edit-models-plugin-credential'
import { CredentialModelsTable } from '@/components/tables/credential-tables/models/models-table'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useCredentialModels } from '@/services/credentials'
import { CredentialType } from '@/types/credential'
import type { PaginationState } from '@tanstack/react-table'
import { useDebounceFn } from 'ahooks'
import { X } from 'lucide-react'
import { memo, useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import ModelsCredentialPolicySetting from '@/components/tables/credential-tables/models/models-credential-policy-setting'

const CredentialModels = () => {
  const { t } = useTranslation()
  const [modelName, setModelName] = useState<string>('')
  const showEditCredentialDialog = useCredentialStore(s => s.showEditCredentialDialog)
  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 20,
  })
  const [filterModelName, setFilterModelName] = useState<string | undefined>('')

  const { isFetching, data } = useCredentialModels({
    search: filterModelName,
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
    reverse: false,
    type: CredentialType.CREDENTIAL_TYPE_MODEL,
  })

  const { run: triggerSearch } = useDebounceFn((v: { toolName?: string | undefined }) => {
    const { toolName } = v
    setFilterModelName(toolName)
  }, { wait: 500 })

  useEffect(() => {
    triggerSearch({ toolName: modelName })
  }, [modelName, triggerSearch])

  const reset = useCallback(() => {
    setModelName('')
    setPagination({
      pageIndex: 0,
      pageSize: 20,
    })
  }, [setModelName])
  const columns = getColumns().map((column) => {
    if (column.header)
      column.header = t(`table.${column.header}`, { ns: 'credentials' }) as string
    return column
  })
  return <div>
    <div className='flex items-center justify-between'>
      <div className="mb-4 flex justify-start gap-4">
        <Input placeholder={t('search.placeholder', { ns: 'credentials' })} value={modelName} onChange={e => setModelName(e.target.value)} className='w-[200px]' />
        <Button variant="outline" onClick={reset}>
          {t('resetSearch', { ns: 'common' })}
          <X className="ml-2 h-4 w-4" color="red" />
        </Button>
      </div>
      <div className='flex shrink-0 items-center gap-x-4'>
        <ModelsCredentialPolicySetting />
        <AddModelsPluginCredential />
      </div>
    </div>
    <CredentialModelsTable
      loading={isFetching}
      pageIndex={pageIndex}
      pageSize={pageSize}
      setPagination={setPagination}
      columns={columns}
      data={data.items ?? []}
      pageCount={data.pagination?.totalPages ?? 0}
      totalCount={data.pagination?.totalCount ?? 0} />
    {showEditCredentialDialog && <EditModelsPluginCredential />}
  </div>
}

export default memo(CredentialModels)
