'use client'

import type { ReactNode } from 'react'
import { useState } from 'react'
import type { TFunction } from 'i18next'
import type { LucideIcon } from 'lucide-react'
import Link from 'next/link'
import {
  ArrowUpRight,
  ChevronDown,
  Code,
  Globe,
  Plug,
  SearchX,
  Zap,
} from 'lucide-react'
import { Trans, useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import CopyToClipboard from '@/components/copy-to-clipboard'
import Loading from '@/components/loading'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import { isAppGone, useApp, useAppActivity } from '@/services/apps'
import type {
  DashboardApp,
  DashboardAppAccess,
  DashboardAppDeployment,
  DashboardAppEnvironmentActivity,
  DashboardAppTriggerChannel,
} from '@/services/apps'
import {
  appRunnerLogsHref,
  builtInEnvironmentValue,
} from '../app-runner-logs/filter-value'
import { formatTimestamp } from '../environments/deployment-detail-utils'
import { workflowVersionName } from '../environments/workflow-version'
import { AppIcon } from './app-icon'
import { DeploymentStatusLabel } from './environment-summary'

const listCrumb = {
  title: 'Apps',
  link: '/dashboard/apps',
}

export function AppDetail({ appId }: { appId: string }) {
  const { t } = useTranslation('apps')
  const { data, error, isError, isLoading, refetch } = useApp(appId)
  const activityQuery = useAppActivity(appId, !!data?.app)

  if (isLoading) {
    return (
      <div className="flex flex-1 items-center justify-center">
        <Loading />
      </div>
    )
  }

  if (isAppGone(error)) {
    return (
      <Page crumbs={[listCrumb]}>
        <div className="flex flex-col items-center justify-center gap-3 rounded-xl border border-dashed py-20 text-center">
          <SearchX aria-hidden className="size-8 text-muted-foreground" />
          <div className="space-y-1">
            <p className="font-medium">{t('detail.goneTitle')}</p>
            <p className="text-sm text-muted-foreground">
              {t('detail.goneDescription')}
            </p>
          </div>
          <Link
            href="/dashboard/apps"
            className={buttonVariants({
              variant: 'outline',
              size: 'sm',
            })}
          >
            {t('detail.backToList')}
          </Link>
        </div>
      </Page>
    )
  }

  if (isError || !data?.app) {
    return (
      <Page crumbs={[listCrumb]}>
        <Alert variant="destructive">
          <AlertTitle>{t('list.errorTitle')}</AlertTitle>
          <AlertDescription>
            <p>{t('list.errorDescription')}</p>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="mt-2"
              onClick={() => refetch()}
            >
              {t('list.retry')}
            </Button>
          </AlertDescription>
        </Alert>
      </Page>
    )
  }

  const deployments = data.deployments ?? []
  const activity: Activity = activityQuery.isError
    ? { kind: 'unavailable' }
    : {
      kind: 'read',
      environments: activityQuery.data?.environments,
    }
  return (
    <Page
      crumbs={[
        listCrumb,
        {
          title: data.app.name ?? appId,
          link: `/dashboard/apps/${appId}`,
          translate: false,
        },
      ]}
    >
      <AppHeader app={data.app} />
      {deployments.some(deployment => !deployment.builtIn) ? (
        <MultiEnvironment
          appId={appId}
          deployments={deployments}
          activity={activity}
        />
      ) : (
        <SingleEnvironment
          appId={appId}
          deployment={deployments[0]}
          activity={activity}
        />
      )}
      <p className="text-sm text-muted-foreground">
        <Trans
          i18nKey="detail.moreAnalysis"
          ns="apps"
          components={{
            dataPush: (
              <Link
                href="/dashboard/otel"
                className="text-primary hover:underline"
              />
            ),
          }}
        />
      </p>
    </Page>
  )
}

function Page({
  crumbs,
  children,
}: {
  crumbs: {
    title: string;
    link: string;
    translate?: boolean;
  }[];
  children: ReactNode;
}) {
  return (
    <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
      <BreadCrumb items={crumbs} />
      <div className="max-w-5xl space-y-4">{children}</div>
    </div>
  )
}

function AppHeader({ app }: { app: DashboardApp }) {
  const { t } = useTranslation('apps')
  const creator = app.creator?.name || app.creator?.email
  return (
    <div className="flex items-start gap-4">
      <AppIcon app={app} className="size-12 text-2xl" />
      <div className="min-w-0 space-y-1">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="truncate text-2xl font-semibold tracking-tight">
            {app.name}
          </h1>
          <Badge variant="secondary">
            {t(`type.${app.type ?? 'APP_TYPE_UNSPECIFIED'}`)}
          </Badge>
        </div>
        <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted-foreground">
          <span>
            {t('detail.workspace', {
              name: app.workspace?.displayName || t('workspace.unavailable'),
            })}
          </span>
          <span>
            {t('detail.creator', { name: creator || t('creator.unavailable') })}
          </span>
          <span>
            {t('detail.createdAt', { time: formatTimestamp(app.createdAt) })}
          </span>
        </div>
      </div>
    </div>
  )
}

function SingleEnvironment({
  appId,
  deployment,
  activity,
}: {
  appId: string;
  deployment: DashboardAppDeployment | undefined;
  activity: Activity;
}) {
  const { t } = useTranslation('apps')
  const { t: tEnvironment } = useTranslation('environment')
  return (
    <section className="overflow-hidden rounded-xl border bg-card">
      <div className="flex flex-wrap items-center gap-3 px-5 py-3">
        {deployment?.version ? (
          <span className="font-medium">
            {workflowVersionName(deployment.version, tEnvironment)}
          </span>
        ) : null}
        {deployment ? (
          <DeploymentStatusLabel status={deployment.status} />
        ) : (
          <span className="text-sm text-muted-foreground">
            {t('environments.notDeployed')}
          </span>
        )}
      </div>
      <DeploymentFacts
        appId={appId}
        deployment={deployment}
        activity={activity}
        t={t}
      />
    </section>
  )
}

function MultiEnvironment({
  appId,
  deployments,
  activity,
}: {
  appId: string;
  deployments: DashboardAppDeployment[];
  activity: Activity;
}) {
  const { t } = useTranslation('apps')
  const { t: tEnvironment } = useTranslation('environment')
  return (
    <>
      <dl
        aria-label={t('detail.overview')}
        className="grid grid-cols-2 divide-x rounded-xl border bg-card"
      >
        <div className="px-5 py-3">
          <dt className="text-xs text-muted-foreground">
            {t('detail.runningEnvironments')}
          </dt>
          <dd className="mt-1 text-2xl font-semibold tracking-tight tabular-nums">
            {
              deployments.filter(
                deployment =>
                  deployment.status === 'APP_DEPLOYMENT_STATUS_RUNNING',
              ).length
            }
          </dd>
        </div>
        <div className="px-5 py-3">
          <dt className="text-xs text-muted-foreground">
            {t('detail.totalCalls')}
          </dt>
          <dd className="mt-1 text-2xl font-semibold tracking-tight">
            <Metric value={totalCalls(appId, activity)} t={t} />
          </dd>
        </div>
      </dl>
      <h2 className="text-sm font-medium text-muted-foreground">
        {t('detail.environments')}
      </h2>
      <div className="space-y-3">
        {deployments.map(deployment => (
          <section
            key={deployment.builtIn ? 'built-in' : deployment.environment?.id}
            aria-label={environmentName(deployment, t)}
            className="overflow-hidden rounded-xl border bg-card"
          >
            <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-3">
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                <Badge
                  variant="secondary"
                  className={cn(
                    !deployment.builtIn && 'bg-primary/10 text-primary',
                  )}
                >
                  {environmentName(deployment, t)}
                </Badge>
                {deployment.version ? (
                  <span className="font-medium">
                    {workflowVersionName(deployment.version, tEnvironment)}
                  </span>
                ) : null}
                <VersionRelation
                  versionsBehind={deployment.versionsBehind}
                  t={t}
                />
              </div>
              <DeploymentStatusLabel status={deployment.status} />
            </div>
            <DeploymentFacts
              appId={appId}
              deployment={deployment}
              activity={activity}
              t={t}
            />
          </section>
        ))}
      </div>
    </>
  )
}

function environmentName(deployment: DashboardAppDeployment, t: TFunction) {
  return deployment.builtIn
    ? t('environments.builtIn')
    : deployment.environment?.displayName || deployment.environment?.id || ''
}

function VersionRelation({
  versionsBehind,
  t,
}: {
  versionsBehind: number | undefined;
  t: TFunction;
}) {
  if (versionsBehind === undefined) return null
  if (versionsBehind === 0) {
    return (
      <Badge variant="outline" className="border-primary/30 text-primary">
        {t('detail.latest')}
      </Badge>
    )
  }
  return (
    <Badge variant="outline" className="text-muted-foreground">
      {t('detail.behind', { count: versionsBehind })}
    </Badge>
  )
}

type Activity
  = | { kind: 'unavailable' }
  | {
    kind: 'read';
    environments: DashboardAppEnvironmentActivity[] | undefined;
  }

type MetricValue
  = | { kind: 'unavailable' }
  | { kind: 'pending' }
  | {
    kind: 'shown';
    text: string;
    href?: string;
  }

const noValue: MetricValue = {
  kind: 'shown',
  text: '—',
}

function environmentActivity(
  deployment: DashboardAppDeployment,
  activity: Activity,
) {
  if (activity.kind === 'unavailable') return 'unavailable'
  if (!activity.environments) return 'pending'
  const found = activity.environments.find(environment =>
    deployment.builtIn
      ? environment.builtIn
      : !environment.builtIn
        && environment.environmentId === deployment.environment?.id,
  )
  return {
    calls: Number(found?.invocationCount ?? 0),
    errors: Number(found?.errorCount ?? 0),
    lastInvokedAt: found?.lastInvokedAt,
  }
}

function totalCalls(appId: string, activity: Activity): MetricValue {
  if (activity.kind === 'unavailable') return activity
  if (!activity.environments) return { kind: 'pending' }
  const total = activity.environments.reduce(
    (sum, environment) => sum + Number(environment.invocationCount ?? 0),
    0,
  )
  return {
    kind: 'shown',
    text: total.toLocaleString(),
    href: total > 0 ? appRunnerLogsHref(appId) : undefined,
  }
}

function formatErrorRate(calls: number, errors: number) {
  if (calls === 0) return '—'
  const rate = (errors / calls) * 100
  if (errors > 0 && rate < 0.1) return '<0.1%'
  return `${Number(rate.toFixed(1))}%`
}

function DeploymentFacts({
  appId,
  deployment,
  activity,
  t,
}: {
  appId: string;
  deployment: DashboardAppDeployment | undefined;
  activity: Activity;
  t: TFunction;
}) {
  const time = formatTimestamp(deployment?.deployedAt)
  const read = deployment
    ? environmentActivity(deployment, activity)
    : undefined
  let calls: MetricValue = noValue
  let errorRate: MetricValue = noValue
  let lastCalled: MetricValue = noValue
  if (read === 'unavailable' || read === 'pending') {
    calls = errorRate = lastCalled = { kind: read }
  }
  else if (deployment && read) {
    const href
      = read.calls > 0
        ? appRunnerLogsHref(
          appId,
          deployment.builtIn
            ? builtInEnvironmentValue
            : deployment.environment?.id,
        )
        : undefined
    calls = {
      kind: 'shown',
      text: read.calls.toLocaleString(),
      href,
    }
    errorRate = {
      kind: 'shown',
      text: formatErrorRate(read.calls, read.errors),
      href,
    }
    lastCalled = {
      kind: 'shown',
      text: formatTimestamp(read.lastInvokedAt),
    }
  }
  return (
    <>
      {deployment?.access ? (
        <AccessSection access={deployment.access} t={t} />
      ) : null}
      <dl className="grid grid-cols-2 gap-4 border-t px-5 py-3 sm:grid-cols-4">
        <Stat label={t('detail.calls')}>
          <Metric value={calls} t={t} />
        </Stat>
        <Stat
          label={
            <Tooltip>
              <TooltipTrigger asChild>
                <span
                  tabIndex={0}
                  className="cursor-help underline decoration-dotted underline-offset-4"
                >
                  {t('detail.errorRate')}
                </span>
              </TooltipTrigger>
              <TooltipContent className="max-w-72">
                {t('detail.errorRateDefinition')}
              </TooltipContent>
            </Tooltip>
          }
        >
          <Metric value={errorRate} t={t} />
        </Stat>
        <Stat
          label={
            deployment && !deployment.builtIn
              ? t('detail.deployedAt')
              : t('detail.publishedAt')
          }
        >
          <span className="font-medium text-foreground tabular-nums">
            {time}
          </span>
        </Stat>
        <Stat label={t('detail.lastCalled')}>
          <Metric value={lastCalled} t={t} />
        </Stat>
      </dl>
    </>
  )
}

function Stat({ label, children }: {
  label: ReactNode;
  children: ReactNode
}) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 text-sm">{children}</dd>
    </div>
  )
}

type AccessChannel = {
  key: string;
  name: string;
  icon: LucideIcon;
  enabled: boolean;
  // Only Web App links out: it is the one channel an admin opens to see whether the app is alive.
  href?: string;
  exposure?: string;
  detail: ReactNode;
}

function EndpointLine({
  endpoint,
  t,
}: {
  endpoint: string | undefined;
  t: TFunction;
}) {
  if (!endpoint) {
    return (
      <span className="text-xs text-muted-foreground">
        {t('detail.noEndpoint')}
      </span>
    )
  }
  return (
    <>
      <span className="min-w-0 font-mono text-xs break-all select-text">
        {endpoint}
      </span>
      <CopyToClipboard
        value={endpoint}
        size={14}
        className="shrink-0 text-muted-foreground"
      />
    </>
  )
}

const notEnabled = <span className="text-xs text-muted-foreground/70">—</span>

function triggerChannel(
  channel: DashboardAppTriggerChannel | undefined,
  t: TFunction,
): AccessChannel {
  const triggers = channel?.triggers ?? []
  const enabled = Boolean(channel?.enabled)
  return {
    key: 'trigger',
    name: t('detail.trigger'),
    icon: Zap,
    enabled,
    exposure: enabled
      ? t('detail.triggerCount', { count: triggers.length })
      : undefined,
    detail:
      triggers.length === 0 ? (
        notEnabled
      ) : (
        <ul className="space-y-1.5">
          {triggers.map((trigger, index) => (
            <li
              key={index}
              className="flex flex-wrap items-center gap-2 text-xs"
            >
              <Badge variant="outline">
                {t(
                  `detail.triggerType.${trigger.type ?? 'DASHBOARD_APP_TRIGGER_TYPE_UNSPECIFIED'}`,
                )}
              </Badge>
              <span>{trigger.title}</span>
              {trigger.providerName ? (
                <span className="text-muted-foreground">
                  {trigger.providerName}
                </span>
              ) : null}
              {trigger.status !== 'DASHBOARD_APP_TRIGGER_STATUS_ENABLED' ? (
                <span className="text-muted-foreground">
                  {t(
                    `detail.triggerStatus.${trigger.status ?? 'DASHBOARD_APP_TRIGGER_STATUS_UNSPECIFIED'}`,
                  )}
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      ),
  }
}

function accessChannels(
  access: DashboardAppAccess,
  t: TFunction,
): AccessChannel[] {
  const webApp = access.webApp
  const serviceApi = access.serviceApi
  const mcp = access.mcp
  return [
    {
      key: 'webApp',
      name: t('detail.webApp'),
      icon: Globe,
      enabled: Boolean(webApp?.enabled),
      href: webApp?.enabled ? webApp.endpoint || undefined : undefined,
      detail: webApp?.enabled ? (
        <EndpointLine endpoint={webApp.endpoint} t={t} />
      ) : (
        notEnabled
      ),
    },
    {
      key: 'serviceApi',
      name: t('detail.serviceApi'),
      icon: Code,
      enabled: Boolean(serviceApi?.enabled),
      detail: serviceApi?.enabled ? (
        <EndpointLine endpoint={serviceApi.endpoint} t={t} />
      ) : (
        notEnabled
      ),
    },
    {
      key: 'mcp',
      name: t('detail.mcp'),
      icon: Plug,
      enabled: Boolean(mcp?.enabled),
      // The server code in the URL is the credential: masked, never copyable.
      detail: mcp?.enabled ? (
        <div className="min-w-0">
          <div className="font-mono text-xs break-all text-muted-foreground">
            {mcp.maskedEndpoint || t('detail.noEndpoint')}
          </div>
          <div className="mt-0.5 text-[11px] text-muted-foreground/70">
            {t('detail.mcpInStudio')}
          </div>
        </div>
      ) : (
        notEnabled
      ),
    },
    triggerChannel(access.trigger, t),
  ]
}

function AccessSection({
  access,
  t,
}: {
  access: DashboardAppAccess;
  t: TFunction;
}) {
  const [open, setOpen] = useState(false)
  const channels = accessChannels(access, t)
  return (
    <div className="text-sm">
      <div className="flex flex-wrap items-center gap-1.5 border-t px-5 py-3">
        <span className="mr-1 text-muted-foreground">{t('detail.access')}</span>
        {channels.map(({ key, ...channel }) => (
          <Channel key={key} {...channel} t={t} />
        ))}
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="ml-auto text-muted-foreground"
          aria-expanded={open}
          onClick={() => setOpen(current => !current)}
        >
          {t('detail.endpoints')}
          <ChevronDown
            aria-hidden
            className={cn(
              'size-3.5 transition-transform',
              open && 'rotate-180',
            )}
          />
        </Button>
      </div>
      {open ? (
        <dl className="space-y-2.5 border-t bg-muted/30 px-5 py-3">
          {channels.map(({ key, name, detail }) => (
            <div key={key} className="flex items-center gap-3">
              <dt className="w-20 shrink-0 text-xs text-muted-foreground">
                {name}
              </dt>
              <dd className="flex min-w-0 flex-1 items-center gap-1">
                {detail}
              </dd>
            </div>
          ))}
        </dl>
      ) : null}
    </div>
  )
}

function Channel({
  name,
  icon: Icon,
  enabled,
  href,
  exposure,
  t,
}: Omit<AccessChannel, 'key' | 'detail'> & { t: TFunction }) {
  const tip = enabled
    ? [
      t('detail.channelOn'),
      exposure,
      href ? t('detail.openWebApp') : undefined,
    ]
      .filter(Boolean)
      .join(' · ')
    : t('detail.channelOff')
  const className = cn(
    'inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-xs whitespace-nowrap transition-colors',
    enabled
      ? 'border bg-card font-medium text-foreground shadow-xs'
      : 'border border-dashed text-muted-foreground/70',
    href ? 'hover:bg-accent' : 'cursor-default',
  )
  const content = (
    <>
      <Icon
        aria-hidden
        className={cn(
          'size-3.5',
          enabled ? 'text-foreground' : 'text-muted-foreground/60',
        )}
      />
      {name}
      {href ? (
        <ArrowUpRight aria-hidden className="size-3 text-muted-foreground" />
      ) : null}
      <span className="sr-only">
        {t(enabled ? 'detail.channelOn' : 'detail.channelOff')}
      </span>
    </>
  )
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        {href ? (
          <a
            href={href}
            target="_blank"
            rel="noopener noreferrer"
            className={className}
          >
            {content}
          </a>
        ) : (
          <span tabIndex={0} className={className}>
            {content}
          </span>
        )}
      </TooltipTrigger>
      <TooltipContent>{tip}</TooltipContent>
    </Tooltip>
  )
}

function Metric({ value, t }: {
  value: MetricValue;
  t: TFunction
}) {
  if (value.kind === 'pending') {
    return (
      <span
        aria-busy
        className="inline-block h-4 w-8 animate-pulse rounded bg-muted"
      />
    )
  }
  if (value.kind === 'shown' && value.href) {
    return (
      <Link
        href={value.href}
        className="font-medium text-primary tabular-nums hover:underline"
      >
        {value.text}
      </Link>
    )
  }
  if (value.kind === 'shown') {
    return (
      <span className="font-medium text-foreground tabular-nums">
        {value.text}
      </span>
    )
  }
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span tabIndex={0} className="cursor-help font-medium text-foreground">
          —
        </span>
      </TooltipTrigger>
      <TooltipContent>{t('detail.metricsUnavailable')}</TooltipContent>
    </Tooltip>
  )
}
