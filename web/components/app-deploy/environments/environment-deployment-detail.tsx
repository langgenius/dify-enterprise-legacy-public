'use client'

import { useCallback, useMemo, useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { useDebounce } from 'ahooks'
import { ArrowRight, TriangleAlert, X } from 'lucide-react'
import { usePathname, useRouter, useSearchParams } from 'next/navigation'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import Combobox from '@/components/base/combobox'
import { StandardTable } from '@/components/base/standard-table'
import Loading from '@/components/loading'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { requireMillicores } from './cpu'
import type {
  Environment,
  EnvironmentDeployedApp,
  EnvironmentDeployedAppSortBy,
  EnvironmentDeployedAppSortOrder,
} from '@/server/api/appdeploy/v1'
import {
  dividesCpuPool,
  environmentFailure,
  environmentStatusFilter,
  useDeploymentOperations,
  useEnvironment,
  useEnvironmentActivity,
  useEnvironmentDeployedApps,
  useEnvironmentDeploymentAppOptions,
} from '@/services/environments'
import { AppResourcesDialog } from './app-resources-dialog'
import { ModeLabel, StatusBadge } from './badges'
import { DeploymentFailureDetail, getDeploymentHistoryColumns } from './deployment-history-columns'
import { getDeployedAppColumns } from './deployed-apps-columns'
import { EnvironmentActionsMenu } from './environment-actions'
import {
  type VisibleDeploymentOperationOutcome,
  type VisibleRuntimeState,
  operationFailureMessage,
  operationOutcomeFromSearchParam,
  operationOutcomeKeys,
  operationOutcomeSearchParam,
  runtimeStateKeys,
} from './deployment-detail-utils'
import {
  EnvironmentMetric,
  formatCount,
  formatCpuAllocation,
  formatErrorRate,
} from './environment-metrics'
import { UndeployAppDialog } from './undeploy-app-dialog'
import {
  createDeploymentHistoryTimeFilter,
  deploymentHistoryTimeRangeTypes,
} from './deployment-history-time-filter'
import type { DeploymentHistoryTimeRangeType } from './deployment-history-time-filter'

const ALL = 'all'
const RUNTIME_STATES: VisibleRuntimeState[] = [
  'RUNTIME_STATE_RUNNING',
  'RUNTIME_STATE_STARTING',
  'RUNTIME_STATE_STOPPING',
  'RUNTIME_STATE_ERROR',
  'RUNTIME_STATE_UNKNOWN',
]
type OperationType = 'DEPLOYMENT_OPERATION_TYPE_DEPLOY' | 'DEPLOYMENT_OPERATION_TYPE_UNDEPLOY'
const OPERATION_OUTCOMES = [
  'DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS',
  'DEPLOYMENT_OPERATION_OUTCOME_SUCCEEDED',
  'DEPLOYMENT_OPERATION_OUTCOME_FAILED',
] as const
const DEFAULT_APP_SORT_BY: EnvironmentDeployedAppSortBy = 'ENVIRONMENT_DEPLOYED_APP_SORT_BY_RECENT_INVOCATION_COUNT'
const DEFAULT_APP_SORT_ORDER: EnvironmentDeployedAppSortOrder = 'ENVIRONMENT_DEPLOYED_APP_SORT_ORDER_DESCENDING'
const HISTORY_TIME_RANGE_LABEL_KEYS: Record<DeploymentHistoryTimeRangeType, string> = {
  '24h': 'history.last24Hours',
  '7d': 'history.last7Days',
  '30d': 'history.last30Days',
}
type EnvironmentDeploymentDetailProps = {
  environmentId: string
}

function usePageNavigation() {
  const pathname = usePathname()
  const router = useRouter()
  const searchParams = useSearchParams()

  return useCallback((changes: Record<string, string | undefined>) => {
    const next = new URLSearchParams(searchParams.toString())
    Object.entries(changes).forEach(([key, value]) => {
      if (value)
        next.set(key, value)
      else
        next.delete(key)
    })
    const query = next.toString()
    router.replace(query ? `${pathname}?${query}` : pathname, { scroll: false })
  }, [pathname, router, searchParams])
}

export function EnvironmentDeploymentDetail({ environmentId }: EnvironmentDeploymentDetailProps) {
  const { t } = useTranslation('environment')
  const searchParams = useSearchParams()
  const updatePage = usePageNavigation()
  const environmentQuery = useEnvironment(environmentId)
  const [appPagination, setAppPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })
  const [historyPagination, setHistoryPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })
  const [deployedAppSearch, setDeployedAppSearch] = useState('')
  const [appWorkspace, setAppWorkspace] = useState(ALL)
  const [appRuntimeState, setAppRuntimeState] = useState<string>(ALL)
  const [appSortBy, setAppSortBy] = useState<EnvironmentDeployedAppSortBy>(DEFAULT_APP_SORT_BY)
  const [appSortOrder, setAppSortOrder] = useState<EnvironmentDeployedAppSortOrder>(DEFAULT_APP_SORT_ORDER)
  const [operationType, setOperationType] = useState<string>(ALL)
  const [historyTimeFilter, setHistoryTimeFilter] = useState(
    () => createDeploymentHistoryTimeFilter('7d'),
  )
  const [historyAppSearch, setHistoryAppSearch] = useState('')
  const [resourcesApp, setResourcesApp] = useState<EnvironmentDeployedApp>()
  const [undeployApp, setUndeployApp] = useState<EnvironmentDeployedApp>()
  const [expandedOperationId, setExpandedOperationId] = useState<string>()
  const debouncedDeployedAppSearch = useDebounce(deployedAppSearch, { wait: 300 })
  const debouncedHistoryAppSearch = useDebounce(historyAppSearch, { wait: 300 })
  const appId = searchParams.get('appId') || undefined
  const appName = searchParams.get('appName') || undefined
  const selectedTab = searchParams.get('tab') === 'history' ? 'history' : 'apps'
  const operationOutcome = operationOutcomeFromSearchParam(searchParams.get('outcome'))

  const deployedAppsQuery = useEnvironmentDeployedApps({
    environmentId,
    search: debouncedDeployedAppSearch,
    workspaceId: appWorkspace === ALL ? undefined : appWorkspace,
    runtimeState: appRuntimeState === ALL ? undefined : appRuntimeState as VisibleRuntimeState,
    sortBy: appSortBy,
    sortOrder: appSortOrder,
    pageNumber: appPagination.pageIndex + 1,
    resultsPerPage: appPagination.pageSize,
  })
  const deploymentOperationsQuery = useDeploymentOperations({
    environmentId,
    appId,
    since: historyTimeFilter.since,
    until: historyTimeFilter.until,
    type: operationType === ALL ? undefined : operationType as OperationType,
    outcome: operationOutcome,
    pageNumber: historyPagination.pageIndex + 1,
    resultsPerPage: historyPagination.pageSize,
  })
  const historyAppsQuery = useEnvironmentDeploymentAppOptions(environmentId, debouncedHistoryAppSearch)
  const activityQuery = useEnvironmentActivity(useMemo(() => [environmentId], [environmentId]))
  const activity = activityQuery.data?.data?.[0]

  // Rebuilding the column definitions on every render remounts each cell, and a
  // cell now hosts a tooltip that would be torn down mid-hover.
  const showHistory = useCallback((app: EnvironmentDeployedApp) => {
    setHistoryPagination(current => ({
      ...current,
      pageIndex: 0,
    }))
    updatePage({
      tab: 'history',
      appId: app.app?.id,
      appName: app.app?.displayName,
    })
  }, [updatePage])
  const sortApps = useCallback((sortBy: EnvironmentDeployedAppSortBy) => {
    setAppSortOrder(current => appSortBy === sortBy && current === DEFAULT_APP_SORT_ORDER
      ? 'ENVIRONMENT_DEPLOYED_APP_SORT_ORDER_ASCENDING'
      : DEFAULT_APP_SORT_ORDER)
    setAppSortBy(sortBy)
    setAppPagination(current => ({
      ...current,
      pageIndex: 0,
    }))
  }, [appSortBy])
  const historyColumns = useMemo(() => getDeploymentHistoryColumns(t), [t])

  const resetAppFilters = () => {
    setDeployedAppSearch('')
    setAppWorkspace(ALL)
    setAppRuntimeState(ALL)
    setAppSortBy(DEFAULT_APP_SORT_BY)
    setAppSortOrder(DEFAULT_APP_SORT_ORDER)
    setAppPagination(current => ({
      ...current,
      pageIndex: 0,
    }))
  }

  // The app filter is carried in the URL so a history link can name one, so
  // clearing the row has to clear the query too.
  const resetHistoryFilters = () => {
    setOperationType(ALL)
    setHistoryTimeFilter(createDeploymentHistoryTimeFilter('7d'))
    setHistoryAppSearch('')
    setExpandedOperationId(undefined)
    setHistoryPagination(current => ({
      ...current,
      pageIndex: 0,
    }))
    updatePage({
      appId: undefined,
      appName: undefined,
      outcome: undefined,
    })
  }

  const environment = environmentQuery.data?.environment
  const cpuPool = environment === undefined
    ? undefined
    : requireMillicores(environment.cpuPoolMillicores, 'environment.cpuPoolMillicores', 100)
  const divided = Boolean(environment && dividesCpuPool(environment))
  const appColumns = useMemo(() => getDeployedAppColumns(t, {
    divided,
    sortBy: appSortBy,
    sortOrder: appSortOrder,
    onSort: sortApps,
    actions: {
      onHistory: showHistory,
      onEditResources: setResourcesApp,
      onUndeploy: setUndeployApp,
    },
  }), [appSortBy, appSortOrder, divided, sortApps, t, showHistory])
  const appResponse = deployedAppsQuery.data
  const historyResponse = deploymentOperationsQuery.data
  const workspaceOptions = (appResponse?.workspaceOptions ?? []).flatMap((workspace) => {
    if (!workspace.id)
      return []
    return [{
      value: workspace.id,
      label: workspace.displayName || workspace.id,
    }]
  })
  const historyAppOptions = useMemo(() => {
    const options = [{
      value: ALL,
      label: t('history.allApps'),
    }, ...(historyAppsQuery.data?.pages ?? []).flatMap(page => page.data ?? []).flatMap((app) => {
      if (!app.id)
        return []
      return [{
        value: app.id,
        label: app.displayName || app.id,
      }]
    })]
    if (appId && !options.some(option => option.value === appId)) {
      options.splice(1, 0, {
        value: appId,
        label: appName || appId,
      })
    }
    return options
  }, [appId, appName, historyAppsQuery.data?.pages, t])

  if (environmentQuery.isLoading)
    return <div className="flex flex-1 items-center justify-center"><Loading /></div>

  if (environmentQuery.isError || !environment) {
    return (
      <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={[{
          title: 'Environments',
          link: '/dashboard/environments',
        }]} />
        <Alert variant="destructive">
          <AlertTitle>{t('detail.loadError')}</AlertTitle>
          <AlertDescription>{t('detail.loadErrorDescription')}</AlertDescription>
        </Alert>
      </div>
    )
  }

  const visibleStatus = environmentStatusFilter(environment.status)

  return (
    <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
      <BreadCrumb items={[
        {
          title: 'Environments',
          link: '/dashboard/environments',
        },
        {
          title: environment.displayName ?? t('detail.breadcrumb'),
          link: `/dashboard/environments/${environmentId}`,
          translate: false,
        },
      ]}
      />
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <h1 className="text-2xl font-semibold tracking-tight">
              {environment.displayName ?? t('detail.breadcrumb')}
            </h1>
            <StatusBadge status={visibleStatus} failure={environmentFailure(environment)} />
            <span className="text-muted-foreground">·</span>
            <span className="text-sm text-muted-foreground"><ModeLabel mode={environment.mode} /></span>
            <span className="text-muted-foreground">·</span>
            <span className="text-sm whitespace-nowrap text-muted-foreground">
              {formatCpuAllocation(environment)} vCPU
            </span>
            {activity === undefined
              ? null
              : (
                <>
                  <span className="text-muted-foreground">·</span>
                  <span className="text-sm whitespace-nowrap text-muted-foreground">
                    {t('detail.appCount', { count: activity.deployedAppCount ?? 0 })}
                  </span>
                </>
              )}
          </div>
          {environment.description
            ? <p className="text-sm text-muted-foreground">{environment.description}</p>
            : null}
        </div>
        <EnvironmentActionsMenu environment={environment} />
      </div>
      <div className="flex flex-wrap items-baseline gap-x-10 gap-y-3 rounded-xl border bg-card p-5 shadow-sm">
        <span className="text-sm whitespace-nowrap text-muted-foreground">{t('detail.last24Hours')}</span>
        <EnvironmentMetric value={formatCount(activity?.invocationCount)} label={t('detail.invocationsUnit')} />
        <EnvironmentMetric value={formatErrorRate(activity)} label={t('detail.errorRateUnit')} />
        {activity?.failedDeploymentCount
          ? (
            <button
              type="button"
              className="inline-flex items-center gap-1.5 text-sm whitespace-nowrap text-destructive hover:underline"
              onClick={() => updatePage({
                tab: 'history',
                outcome: operationOutcomeSearchParam('DEPLOYMENT_OPERATION_OUTCOME_FAILED'),
              })}
            >
              <TriangleAlert className="size-4" />
              <strong className="text-2xl font-semibold tabular-nums">
                {activity.failedDeploymentCount.toLocaleString()}
              </strong>
              {t('detail.failedDeploymentsUnit')}
              <ArrowRight className="size-3.5" />
            </button>
          )
          : null}
      </div>
      <Tabs value={selectedTab} onValueChange={value => updatePage({ tab: value === 'history' ? 'history' : undefined })} className="gap-5">
        <TabsList className="h-auto w-full justify-start gap-8 rounded-none border-b bg-transparent p-0">
          <TabsTrigger
            value="apps"
            className="-mb-px h-10 flex-none cursor-pointer rounded-none border-0 border-b-2 border-transparent px-0 text-sm font-semibold text-muted-foreground shadow-none hover:text-foreground data-[state=active]:border-primary data-[state=active]:bg-transparent data-[state=active]:text-primary data-[state=active]:shadow-none"
          >
            {t('detail.appsTab')}
          </TabsTrigger>
          <TabsTrigger
            value="history"
            className="-mb-px h-10 flex-none cursor-pointer rounded-none border-0 border-b-2 border-transparent px-0 text-sm font-semibold text-muted-foreground shadow-none hover:text-foreground data-[state=active]:border-primary data-[state=active]:bg-transparent data-[state=active]:text-primary data-[state=active]:shadow-none"
          >
            {t('detail.historyTab')}
          </TabsTrigger>
        </TabsList>
        <TabsContent value="apps" className="space-y-4">
          <div className="flex flex-wrap items-center gap-3">
            <Input
              className="w-[220px]"
              value={deployedAppSearch}
              maxLength={128}
              onChange={(event) => {
                setDeployedAppSearch(event.target.value)
                setAppPagination(current => ({
                  ...current,
                  pageIndex: 0,
                }))
              }}
              placeholder={t('apps.search')}
            />
            <Select value={appWorkspace} onValueChange={(workspaceId) => {
              setAppWorkspace(workspaceId)
              setAppPagination(current => ({
                ...current,
                pageIndex: 0,
              }))
            }}>
              <SelectTrigger className="w-[190px]"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>{t('apps.workspaceFilter')}</SelectItem>
                {workspaceOptions.map(workspace => (
                  <SelectItem key={workspace.value} value={workspace.value}>{workspace.label}</SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Select value={appRuntimeState} onValueChange={(value) => {
              setAppRuntimeState(value)
              setAppPagination(current => ({
                ...current,
                pageIndex: 0,
              }))
            }}>
              <SelectTrigger className="w-[180px]"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>{t('apps.allRuntimeStates')}</SelectItem>
                {RUNTIME_STATES.map(runtimeState => <SelectItem key={runtimeState} value={runtimeState}>{t(runtimeStateKeys[runtimeState])}</SelectItem>)}
              </SelectContent>
            </Select>
            <Button variant="outline" onClick={resetAppFilters}>
              {t('reset', { ns: 'common' })}
              <X className="ml-2 size-4 text-destructive" />
            </Button>
          </div>
          {deployedAppsQuery.isError ? <Alert variant="destructive"><AlertTitle>{t('apps.errorTitle')}</AlertTitle><AlertDescription>{t('apps.errorDescription')}</AlertDescription></Alert> : null}
          <StandardTable
            columns={appColumns}
            data={appResponse?.data ?? []}
            loading={deployedAppsQuery.isFetching}
            pageIndex={appPagination.pageIndex}
            pageSize={appPagination.pageSize}
            setPaginationAction={setAppPagination}
            totalCount={appResponse?.pagination?.totalCount ?? 0}
            pageCount={appResponse?.pagination?.totalPages ?? 0}
            summaryDescription={t('apps.summary', { count: appResponse?.pagination?.totalCount ?? 0 })}
            emptyDescription={t('apps.empty')}
            onRowClick={showHistory}
          />
        </TabsContent>
        <TabsContent value="history" className="space-y-4">
          <div className="flex flex-wrap items-center gap-3">
            <Combobox
              options={historyAppOptions}
              value={appId || ALL}
              searchValue={historyAppSearch}
              loading={historyAppsQuery.isLoading}
              loadingMore={historyAppsQuery.isFetchingNextPage}
              hasMore={Boolean(historyAppsQuery.hasNextPage)}
              onSearchChange={setHistoryAppSearch}
              onLoadMore={() => historyAppsQuery.fetchNextPage()}
              onChange={(nextAppId) => {
                const selectedAppId = nextAppId && nextAppId !== ALL ? nextAppId : undefined
                const app = historyAppOptions.find(option => option.value === selectedAppId)
                setHistoryPagination(current => ({
                  ...current,
                  pageIndex: 0,
                }))
                updatePage({
                  appId: selectedAppId,
                  appName: selectedAppId ? app?.label : undefined,
                })
              }}
              closeAfterSelect
              placeholder={t('history.allApps')}
              searchPlaceholder={t('history.search')}
              noResultText={t('history.noApps')}
            />
            <Select value={historyTimeFilter.type} onValueChange={(value: DeploymentHistoryTimeRangeType) => {
              setHistoryTimeFilter(createDeploymentHistoryTimeFilter(value))
              setHistoryPagination(current => ({
                ...current,
                pageIndex: 0,
              }))
            }}>
              <SelectTrigger className="w-[170px]"><SelectValue /></SelectTrigger>
              <SelectContent>
                {deploymentHistoryTimeRangeTypes.map(type => (
                  <SelectItem key={type} value={type}>{t(HISTORY_TIME_RANGE_LABEL_KEYS[type])}</SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Select value={operationType} onValueChange={(value) => {
              setOperationType(value)
              setHistoryPagination(current => ({
                ...current,
                pageIndex: 0,
              }))
            }}>
              <SelectTrigger className="w-[170px]"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>{t('history.allTypes')}</SelectItem>
                <SelectItem value="DEPLOYMENT_OPERATION_TYPE_DEPLOY">{t('history.type.deploy')}</SelectItem>
                <SelectItem value="DEPLOYMENT_OPERATION_TYPE_UNDEPLOY">{t('history.type.undeploy')}</SelectItem>
              </SelectContent>
            </Select>
            <Select value={operationOutcome ?? ALL} onValueChange={(value) => {
              setHistoryPagination(current => ({
                ...current,
                pageIndex: 0,
              }))
              updatePage({
                outcome: value === ALL
                  ? undefined
                  : operationOutcomeSearchParam(value as VisibleDeploymentOperationOutcome),
              })
            }}>
              <SelectTrigger className="w-[180px]"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>{t('history.allStatuses')}</SelectItem>
                {OPERATION_OUTCOMES.map(outcome => <SelectItem key={outcome} value={outcome}>{t(operationOutcomeKeys[outcome])}</SelectItem>)}
              </SelectContent>
            </Select>
            <Button variant="outline" onClick={resetHistoryFilters}>
              {t('reset', { ns: 'common' })}
              <X className="ml-2 size-4 text-destructive" />
            </Button>
          </div>
          {deploymentOperationsQuery.isError ? <Alert variant="destructive"><AlertTitle>{t('history.errorTitle')}</AlertTitle><AlertDescription>{t('history.errorDescription')}</AlertDescription></Alert> : null}
          <StandardTable
            columns={historyColumns}
            data={historyResponse?.data ?? []}
            loading={deploymentOperationsQuery.isFetching}
            pageIndex={historyPagination.pageIndex}
            pageSize={historyPagination.pageSize}
            setPaginationAction={setHistoryPagination}
            totalCount={historyResponse?.pagination?.totalCount ?? 0}
            pageCount={historyResponse?.pagination?.totalPages ?? 0}
            summaryDescription={t('history.summary', { count: historyResponse?.pagination?.totalCount ?? 0 })}
            emptyDescription={t('history.empty')}
            isRowClickable={operation => Boolean(operationFailureMessage(operation))}
            onRowClick={operation => setExpandedOperationId(
              current => current === operation.id ? undefined : operation.id,
            )}
            expandedId={expandedOperationId}
            renderExpandedRow={operation => operation.id === expandedOperationId
              ? <DeploymentFailureDetail operation={operation} t={t} />
              : null}
          />
        </TabsContent>
      </Tabs>
      {!divided || cpuPool === undefined || !resourcesApp
        ? null
        : (
          <AppResourcesDialog
            environmentId={environmentId}
            environmentCpuPoolMillicores={cpuPool}
            cpuHeldByOtherAppsMillicores={cpuHeldByOtherApps(environment, resourcesApp)}
            app={resourcesApp}
            open
            onOpenChange={(open) => {
              if (!open)
                setResourcesApp(undefined)
            }}
          />
        )}
      <UndeployAppDialog
        environmentId={environmentId}
        environmentName={environment.displayName ?? t('detail.breadcrumb')}
        app={undeployApp}
        open={Boolean(undeployApp)}
        onOpenChange={(open) => {
          if (!open)
            setUndeployApp(undefined)
        }}
      />
    </div>
  )
}

// Only apps that hold their share are checked against the pool, so a parked app
// leaves room the way an undeployed one does. Mirrors admitShare on the server,
// which is authoritative -- this only spares the operator a refused save.
function cpuHeldByOtherApps(
  environment: Environment,
  editing: EnvironmentDeployedApp,
): number {
  const own = editing.occupiesPool
    ? requireMillicores(editing.sizing?.isolatedCpuMillicores, 'app.sizing.isolatedCpuMillicores', 100)
    : 0
  const occupied = requireMillicores(environment.usage?.occupiedCpuMillicores, 'environment.usage.occupiedCpuMillicores')
  return Math.max(0, occupied - own)
}
