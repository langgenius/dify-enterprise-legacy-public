'use client'
import { useEffect, useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { FilterIcon, SearchIcon, X } from 'lucide-react'
import { useDebounceFn } from 'ahooks'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import { getColumns } from '@/components/tables/plugin-manage-table/columns'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Button } from '@/components/ui/button'
import { PluginCategoryEnum, useListInstalledPlugins } from '@/services/plugin-manage'
import { PluginManageTable } from '@/components/tables/plugin-manage-table/plugin-manage-table'
import StrategySettingModal from '@/components/tables/plugin-manage-table/strategy-setting-modal'
import InstallPlugin from '@/components/tables/plugin-manage-table/components/install-plugin'
import type { PluginItem } from '@/server/api/plugin_manager'
import { GlobalEnvModal } from '@/components/tables/plugin-manage-table/global-env-modal'
import { usePluginManageStore } from '@/components/tables/plugin-manage-table/store'

export default function PluginManagePage() {
  const { t } = useTranslation()
  const [category, setCategory] = useState('all')
  const [keyword, setKeyword] = useState('')
  const isEnvEnabled = usePluginManageStore(s => Boolean(s.features.env?.enabled))

  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })
  const [categoryFilter, setCategoryFilter] = useState('all')
  const [keywordFilter, setKeywordFilter] = useState('')

  const { data: plugins, isFetching } = useListInstalledPlugins({
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
    category: categoryFilter,
    keyword: keywordFilter,
  })

  const { run: updateFilter } = useDebounceFn((value) => {
    const { category, keyword } = value
    setCategoryFilter(category)
    setKeywordFilter(keyword)
  }, { wait: 500 })
  useEffect(() => {
    updateFilter({
      category,
      keyword,
    })
  }, [updateFilter, category, keyword])

  const reset = () => {
    setPagination({
      pageIndex: 0,
      pageSize: 10,
    })
    setCategory('all')
    setKeyword('')
  }

  const breadcrumbItems = [{
    title: 'PluginManage',
    link: '/dashboard/plugin-manage',
  }]
  const columns = getColumns().map((column) => {
    if (column.header && typeof column.header === 'string')
      column.header = t(`table.${column.header}`, { ns: 'pluginManage' }) as string
    return column
  })

  return (
    <>
      <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={breadcrumbItems} />

        <div className="flex items-start justify-between">
          <Heading
            title={t('title', { ns: 'pluginManage' })}
            description={t('description', { ns: 'pluginManage' })}
          />
          <div className='flex items-center gap-x-4'>
            {isEnvEnabled && <GlobalEnvModal />}
            <StrategySettingModal />
          </div>
        </div>
        <Separator />
        <div className='flex items-center justify-between'>
          <div className="flex justify-start gap-4">
            <Select value={category} onValueChange={setCategory}>
              <SelectTrigger className="w-[200px]">
                <div className='flex items-center'>
                  <FilterIcon className='mr-1 h-4 w-4' />
                  <SelectValue placeholder={t('filterOptions.placeholder', { ns: 'pluginManage' })} />
                </div>
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="all">{t('filterOptions.all', { ns: 'pluginManage' })}</SelectItem>
                  <SelectItem value={PluginCategoryEnum.MODEL}>{t('filterOptions.model', { ns: 'pluginManage' })}</SelectItem>
                  <SelectItem value={PluginCategoryEnum.TOOL}>{t('filterOptions.tool', { ns: 'pluginManage' })}</SelectItem>
                  <SelectItem value={PluginCategoryEnum.TRIGGER}>{t('filterOptions.trigger', { ns: 'pluginManage' })}</SelectItem>
                  <SelectItem value={PluginCategoryEnum.AGENT_STRATEGY}>{t('filterOptions.agentStrategy', { ns: 'pluginManage' })}</SelectItem>
                  <SelectItem value={PluginCategoryEnum.EXTENSION}>{t('filterOptions.extension', { ns: 'pluginManage' })}</SelectItem>
                  <SelectItem value={PluginCategoryEnum.DATA_SOURCE}>{t('filterOptions.dataSource', { ns: 'pluginManage' })}</SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
            <div className='relative'>
              <SearchIcon className='absolute mt-2.5 ml-2 h-4 w-4 text-gray-400' />
              <Input
                placeholder={t('filterOptions.id', { ns: 'pluginManage' }) as string}
                value={keyword}
                onChange={event => setKeyword(event.target.value)}
                className="w-[200px] pl-8"
              />
            </div>
            <Button variant="outline" className='hover:text-destructive' onClick={reset}>
              {t('reset', { ns: 'common' })}
              <X className="ml-2 h-4 w-4" />
            </Button>
          </div>
          <InstallPlugin />
        </div>

        <PluginManageTable
          pageIndex={pageIndex}
          pageSize={pageSize}
          setPaginationAction={setPagination}
          columns={columns}
          loading={isFetching}
          totalCount={plugins.pagination?.totalCount ?? 0}
          data={(plugins.data as unknown as PluginItem[]) ?? []}
          pageCount={plugins.pagination?.totalPages ?? 0}
        />
      </div >
    </>
  )
}
