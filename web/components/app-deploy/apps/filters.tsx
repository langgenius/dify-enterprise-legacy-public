'use client'

import { useState } from 'react'
import type { ReactNode } from 'react'
import { useDebounce } from 'ahooks'
import { Check, ChevronDown, RotateCcw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { cn } from '@/lib/utils'
import type { AppType, DashboardAppStatusFilter } from '@/services/apps'
import { useWorkspaceOptions } from '@/services/workspaces'
import { statusClassNames } from './environment-summary'

export type AppFilterValue = {
  workspaceIds: string[]
  statuses: DashboardAppStatusFilter[]
  appTypes: AppType[]
}

export const emptyAppFilters: AppFilterValue = {
  workspaceIds: [],
  statuses: [],
  appTypes: [],
}

export function hasAppFilters(value: AppFilterValue) {
  return value.workspaceIds.length > 0 || value.statuses.length > 0 || value.appTypes.length > 0
}

const statusOptions: {
  value: DashboardAppStatusFilter,
  label: string,
  dot: string,
  covers?: DashboardAppStatusFilter[]
}[] = [
  {
    value: 'DASHBOARD_APP_STATUS_FILTER_RUNNING',
    label: 'status.APP_DEPLOYMENT_STATUS_RUNNING',
    dot: statusClassNames.APP_DEPLOYMENT_STATUS_RUNNING.dot,
  },
  {
    value: 'DASHBOARD_APP_STATUS_FILTER_DEPLOYING',
    label: 'status.APP_DEPLOYMENT_STATUS_DEPLOYING',
    dot: statusClassNames.APP_DEPLOYMENT_STATUS_DEPLOYING.dot,
    // Undeploying has its own count in the summary but no option of its own.
    covers: ['DASHBOARD_APP_STATUS_FILTER_UNDEPLOYING'],
  },
  {
    value: 'DASHBOARD_APP_STATUS_FILTER_FAILED',
    label: 'status.APP_DEPLOYMENT_STATUS_FAILED',
    dot: statusClassNames.APP_DEPLOYMENT_STATUS_FAILED.dot,
  },
  {
    value: 'DASHBOARD_APP_STATUS_FILTER_ABNORMAL',
    label: 'status.APP_DEPLOYMENT_STATUS_ABNORMAL',
    dot: statusClassNames.APP_DEPLOYMENT_STATUS_ABNORMAL.dot,
  },
  {
    value: 'DASHBOARD_APP_STATUS_FILTER_NOT_DEPLOYED',
    label: 'environments.notDeployed',
    dot: 'bg-muted-foreground/40',
  },
]

export function appStatusFilters(value: AppFilterValue): DashboardAppStatusFilter[] {
  return value.statuses.flatMap(status => [
    status,
    ...(statusOptions.find(option => option.value === status)?.covers ?? []),
  ])
}

const typeOptions: AppType[] = [
  'APP_TYPE_CHAT',
  'APP_TYPE_AGENT_CHAT',
  'APP_TYPE_COMPLETION',
  'APP_TYPE_ADVANCED_CHAT',
  'APP_TYPE_WORKFLOW',
  'APP_TYPE_AGENT',
]

type Option = {
  value: string
  label: string
  dot?: string
}

function toggle<T>(selected: T[], value: T) {
  return selected.includes(value) ? selected.filter(item => item !== value) : [...selected, value]
}

function MultiSelectFilter({ label, allLabel, options, selected, onChange, search, footer }: {
  label: string
  allLabel: string
  options: Option[]
  selected: string[]
  onChange: (selected: string[]) => void
  search?: {
    value: string,
    onChange: (value: string) => void,
    placeholder: string
  }
  footer?: ReactNode
}) {
  const { t } = useTranslation('apps')
  const active = selected.length > 0
  const trigger = (
    <Button
      variant="outline"
      aria-label={label}
      className={cn('justify-between gap-2 font-normal', active && 'border-primary text-primary')}
    >
      {active ? label : allLabel}
      {active ? <Badge className="px-1.5 tabular-nums">{selected.length}</Badge> : null}
      <ChevronDown aria-hidden className="size-4 opacity-60" />
    </Button>
  )

  if (!search) {
    return (
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>{trigger}</DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-64">
          {options.map(option => (
            <DropdownMenuCheckboxItem
              key={option.value}
              checked={selected.includes(option.value)}
              onCheckedChange={() => onChange(toggle(selected, option.value))}
              onSelect={event => event.preventDefault()}
            >
              {option.dot ? <span aria-hidden className={cn('size-1.5 rounded-full', option.dot)} /> : null}
              <span className="truncate">{option.label}</span>
            </DropdownMenuCheckboxItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    )
  }

  return (
    <Popover>
      <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      <PopoverContent align="start" className="w-64 p-0">
        <Command shouldFilter={false}>
          <CommandInput value={search.value} onValueChange={search.onChange} placeholder={search.placeholder} />
          <CommandList aria-multiselectable>
            <CommandEmpty>{t('filters.noOption')}</CommandEmpty>
            <CommandGroup>
              {options.map(option => (
                <CommandItem
                  key={option.value}
                  value={option.value}
                  aria-checked={selected.includes(option.value)}
                  onSelect={() => onChange(toggle(selected, option.value))}
                >
                  <span
                    aria-hidden
                    className={cn('flex size-4 shrink-0 items-center justify-center rounded-[4px] border border-input shadow-xs', selected.includes(option.value) && 'border-primary bg-primary text-primary-foreground')}
                  >
                    {selected.includes(option.value) ? <Check className="size-3.5" /> : null}
                  </span>
                  {option.dot ? <span aria-hidden className={cn('size-1.5 rounded-full', option.dot)} /> : null}
                  <span className="truncate">{option.label}</span>
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
        {footer}
      </PopoverContent>
    </Popover>
  )
}

function WorkspaceFilter({ selected, onChange }: {
  selected: string[]
  onChange: (selected: string[]) => void
}) {
  const { t } = useTranslation('apps')
  const [search, setSearch] = useState('')
  const appliedSearch = useDebounce(search, { wait: 400 })
  const workspaces = useWorkspaceOptions(appliedSearch)
  const options = (workspaces.data?.pages ?? []).flatMap(page => page.data ?? []).flatMap(workspace =>
    workspace.id
      ? [{
        value: workspace.id,
        label: workspace.name || workspace.id,
      }]
      : [])
  return (
    <MultiSelectFilter
      label={t('filters.workspace')}
      allLabel={t('filters.allWorkspaces')}
      options={options}
      selected={selected}
      onChange={onChange}
      search={{
        value: search,
        onChange: setSearch,
        placeholder: t('filters.searchWorkspace'),
      }}
      footer={workspaces.hasNextPage
        ? (
          <div className="border-t p-1">
            <Button
              variant="ghost"
              size="sm"
              className="w-full"
              disabled={workspaces.isFetchingNextPage}
              onClick={() => workspaces.fetchNextPage()}
            >
              {t('filters.loadMore')}
            </Button>
          </div>
        )
        : null}
    />
  )
}

export function AppFilters({ value, onChange }: {
  value: AppFilterValue
  onChange: (value: AppFilterValue) => void
}) {
  const { t } = useTranslation('apps')
  return (
    <>
      <WorkspaceFilter
        selected={value.workspaceIds}
        onChange={workspaceIds => onChange({
          ...value,
          workspaceIds,
        })}
      />
      <MultiSelectFilter
        label={t('filters.status')}
        allLabel={t('filters.allStatuses')}
        options={statusOptions.map(option => ({
          ...option,
          label: t(option.label),
        }))}
        selected={value.statuses}
        onChange={statuses => onChange({
          ...value,
          statuses: statuses as DashboardAppStatusFilter[],
        })}
      />
      <MultiSelectFilter
        label={t('filters.type')}
        allLabel={t('filters.allTypes')}
        options={typeOptions.map(type => ({
          value: type,
          label: t(`type.${type}`),
        }))}
        selected={value.appTypes}
        onChange={appTypes => onChange({
          ...value,
          appTypes: appTypes as AppType[],
        })}
      />
      {hasAppFilters(value)
        ? (
          <Button variant="ghost" className="text-muted-foreground" onClick={() => onChange(emptyAppFilters)}>
            <RotateCcw aria-hidden className="size-4" />
            {t('filters.reset')}
          </Button>
        )
        : null}
    </>
  )
}
