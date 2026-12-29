'use client'

import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import {
  useLogExporterStatus,
  useMetricExporterStatus,
  useOtelExporterEndpoints,
  useOtelExporterStatus,
  useToggleAllEndpoints,
  useToggleLogsEndpoint,
  useToggleMetricsEndpoint,
  useToggleTracesEndpoint,
  useTraceExporterStatus,
} from '@/services/otel'
import type { EndpointReply } from '@/services/otel'
import type { OtelExporterEndpoint, OtelExporterStatusReply } from '@/server/api/enterprise'
import Loading from '@/components/loading'
import { useDayjs } from '@/hooks/use-dayjs'
import { useCallback } from 'react'
import { toast } from 'sonner'
import ToggleServiceDialog from './toggle-service-dialog'
import { ParameterConfigDialog } from './parameter-config-dialog'

function formatBytes(bytes: number | undefined): string {
  if (bytes === undefined || bytes === 0)
    return '0MB'
  const mb = bytes / (1024 * 1024)
  return `${mb.toFixed(2)}MB`
}

type ServiceStatusInfo = {
  text: string
  colorClass: string
  description: string
}

function getServiceStatus(
  status: OtelExporterStatusReply | undefined,
  isEnabled: boolean,
  t: (key: string, options?: { ns: string }) => string,
): ServiceStatusInfo {
  if (!isEnabled) {
    return {
      text: t('dataPush.serviceDisabled', { ns: 'otel' }),
      description: t('dataPush.serviceDisabledDescription', { ns: 'otel' }),
      colorClass: 'bg-muted-foreground',
    }
  }

  if (status?.status === 'RUNNING') {
    return {
      text: t('dataPush.serviceRunning', { ns: 'otel' }),
      description: t('dataPush.serviceRunningDescription', { ns: 'otel' }),
      colorClass: 'bg-green-500',
    }
  }

  if (status?.status === 'ERROR') {
    return {
      text: t('dataPush.serviceError', { ns: 'otel' }),
      description: t('dataPush.serviceErrorDescription', { ns: 'otel' }),
      colorClass: 'bg-orange-500',
    }
  }
  if (status?.status === 'STOPPED') {
    return {
      text: t('dataPush.serviceStopped', { ns: 'otel' }),
      description: t('dataPush.serviceStoppedDescription', { ns: 'otel' }),
      colorClass: 'bg-muted-foreground',
    }
  }

  return {
    text: t('dataPush.serviceUnknown', { ns: 'otel' }),
    description: t('dataPush.serviceUnknownDescription', { ns: 'otel' }),
    colorClass: 'bg-muted-foreground',
  }
}

type EndpointStatusCardProps = {
  status: OtelExporterStatusReply | undefined
  endpoint: OtelExporterEndpoint | undefined
  title: string
  actions?: React.ReactNode
}

function hasConfiguredEndpoint(endpoint: OtelExporterEndpoint | undefined): boolean {
  return Boolean(endpoint?.endpoint?.trim())
}

function EndpointStatusCard({ status, endpoint, title, actions }: EndpointStatusCardProps) {
  const { t } = useTranslation()
  const dayjs = useDayjs()

  const isEnabled = Boolean(endpoint?.enabled) && hasConfiguredEndpoint(endpoint)
  const serviceStatus = getServiceStatus(status, isEnabled, t)
  const connectedAt = status?.connectedAt
    ? dayjs(status.connectedAt).format('YYYY-MM-DD HH:mm:ss')
    : '--'

  return (
    <Card className='pt-4'>
      <CardContent className='flex flex-col gap-4 pt-3'>
        <div className='flex items-start justify-between'>
          <div className='flex flex-col gap-1'>
            <CardTitle className='text-base'>{title}</CardTitle>
            <div className='flex items-center gap-2'>
              <span
                className={`size-2.5 shrink-0 rounded-full ${serviceStatus.colorClass}`}
                aria-hidden
              />
              <span className='text-sm'>
                {serviceStatus.text}
              </span>
            </div>
          </div>
          {actions}
        </div>

        <div className='grid grid-cols-3 gap-3 rounded-lg bg-muted/50 p-4'>
          <div className='flex flex-col gap-2'>
            <span className='text-sm'>{t('dataPush.connectedAt', { ns: 'otel' })}</span>
            <span className='font-semibold'>{connectedAt}</span>
          </div>
          <div className='flex flex-col gap-2'>
            <span className='text-sm'>{t('dataPush.bytesPushed', { ns: 'otel' })}</span>
            <span className='font-semibold'>{formatBytes(status?.bytesPushed)}</span>
          </div>
          <div className='flex flex-col gap-2'>
            <span className='text-sm'>{t('dataPush.itemsBuffered', { ns: 'otel' })}</span>
            <span className='font-semibold'>{status?.itemsInQueue}</span>
          </div>
        </div>

        <pre className='max-h-[200px] overflow-auto rounded-md border border-input bg-muted p-3 font-mono text-xs'>
          {status?.logs?.trim() || ''}
        </pre>
      </CardContent>
    </Card>
  )
}

export function DataPushConfig() {
  const { t } = useTranslation()
  const { data: endpoints, isPending: isEndpointPending } = useOtelExporterEndpoints(false)

  const isDedicated = endpoints?.mode === 'OTEL_ENDPOINT_MODE_DEDICATED'

  if (isEndpointPending) {
    return <div className='flex h-96 items-center justify-center'>
      <Loading />
    </div>
  }
  if (!endpoints) {
    return <div className='flex h-96 items-center justify-center gap-2'>
      <p className='text-center'>{t('dataPush.notConfigured', { ns: 'otel' })}</p>
      <ParameterConfigDialog isInitial={true}>
        <Button variant='ghost' className='text-primary'>
          <span className='text-center'>{t('dataPush.clickHereToConfigure', { ns: 'otel' })}</span>
        </Button>
      </ParameterConfigDialog>
    </div>
  }

  if (!isDedicated)
    return <UnifiedMode endpoints={endpoints} />
  return <div className='flex flex-col gap-6'>
    <Metrics endpoints={endpoints} />
    <Traces endpoints={endpoints} />
    <Logs endpoints={endpoints} />
  </div>
}

type UnifiedModeProps = {
  endpoints: EndpointReply | null | undefined
}

function UnifiedMode({ endpoints }: UnifiedModeProps) {
  const { t } = useTranslation()
  const { mutateAsync: toggleAllEndpoints } = useToggleAllEndpoints()
  const { isPending: isUnifiedStatusPending, data: unifiedStatus } = useOtelExporterStatus()
  const referenceEndpoint = endpoints?.metricsEndpoint || endpoints?.tracesEndpoint || endpoints?.logsEndpoint

  const isConfigured = hasConfiguredEndpoint(referenceEndpoint)
  const isEnabled = Boolean(referenceEndpoint?.enabled) && isConfigured

  const handleStopConfirm = useCallback(async () => {
    await toggleAllEndpoints(false)
    toast.success(t('stopService.success', { ns: 'otel' }))
  }, [toggleAllEndpoints, t])
  const handleEnableConfirm = useCallback(async () => {
    await toggleAllEndpoints(true)
    toast.success(t('enableService.success', { ns: 'otel' }))
  }, [toggleAllEndpoints, t])

  if (isUnifiedStatusPending) {
    return <div className='flex h-96 items-center justify-center'>
      <Loading />
    </div>
  }
  const toggleButton = !isConfigured
    ? (
      <ParameterConfigDialog isInitial={false}>
        <Button size='sm'>
          {t('dataPush.enablePushService', { ns: 'otel' })}
        </Button>
      </ParameterConfigDialog>
    )
    : isEnabled
      ? (
        <ToggleServiceDialog
          title={t('stopService.title', { ns: 'otel' })}
          description={t('stopService.description', { ns: 'otel' })}
          onConfirmAction={handleStopConfirm}>
          <Button variant='destructive' size='sm'>
            {t('dataPush.stopPushService', { ns: 'otel' })}
          </Button>
        </ToggleServiceDialog>
      )
      : (
        <ToggleServiceDialog
          title={t('enableService.title', { ns: 'otel' })}
          description={t('enableService.description', { ns: 'otel' })}
          onConfirmAction={handleEnableConfirm}>
          <Button size='sm'>
            {t('dataPush.enablePushService', { ns: 'otel' })}
          </Button>
        </ToggleServiceDialog>
      )

  return (
    <EndpointStatusCard
      endpoint={referenceEndpoint}
      status={unifiedStatus}
      title={t('dataPush.serviceStatusUnified', { ns: 'otel' })}
      actions={toggleButton}
    />
  )
}

type MetricsProps = {
  endpoints: EndpointReply | null | undefined
}

function Metrics({ endpoints }: MetricsProps) {
  const { t } = useTranslation()
  const { isPending: isMetricsFetching, data: metricsStatus } = useMetricExporterStatus()
  const { mutateAsync: toggleMetricsEndpoint } = useToggleMetricsEndpoint()
  const isConfigured = hasConfiguredEndpoint(endpoints?.metricsEndpoint)
  const isEnabled = Boolean(endpoints?.metricsEndpoint?.enabled) && isConfigured

  const handleStopConfirm = useCallback(async () => {
    await toggleMetricsEndpoint(false)
    toast.success(t('stopService.success', { ns: 'otel' }))
  }, [toggleMetricsEndpoint, t])
  const handleEnableConfirm = useCallback(async () => {
    await toggleMetricsEndpoint(true)
    toast.success(t('enableService.success', { ns: 'otel' }))
  }, [toggleMetricsEndpoint, t])
  const toggleButton = !isConfigured
    ? (
      <ParameterConfigDialog isInitial={false} defaultTab='metrics'>
        <Button size='sm'>
          {t('dataPush.enablePushService', { ns: 'otel' })}
        </Button>
      </ParameterConfigDialog>
    )
    : isEnabled
      ? (
        <ToggleServiceDialog
          title={t('stopService.titleFor', {
            ns: 'otel',
            target: 'metrics',
          })}
          description={t('stopService.descriptionFor', {
            ns: 'otel',
            target: 'metrics',
          })}
          onConfirmAction={handleStopConfirm}>
          <Button variant='destructive' size='sm'>
            {t('dataPush.stopPushService', { ns: 'otel' })}
          </Button>
        </ToggleServiceDialog>
      )
      : (
        <ToggleServiceDialog
          title={t('enableService.titleFor', {
            ns: 'otel',
            target: 'metrics',
          })}
          description={t('enableService.descriptionFor', {
            ns: 'otel',
            target: 'metrics',
          })}
          onConfirmAction={handleEnableConfirm}>
          <Button size='sm'>
            {t('dataPush.enablePushService', { ns: 'otel' })}
          </Button>
        </ToggleServiceDialog>
      )

  return isMetricsFetching
    ? <div className='flex h-96 items-center justify-center'>
      <Loading />
    </div>
    : (
      <EndpointStatusCard
        status={metricsStatus}
        endpoint={endpoints?.metricsEndpoint}
        title={t('dataPush.metricsEndpoint', { ns: 'otel' })}
        actions={toggleButton}
      />
    )
}

type TracesProps = {
  endpoints: EndpointReply | null | undefined
}

function Traces({ endpoints }: TracesProps) {
  const { t } = useTranslation()
  const { isPending: isTracesFetching, data: tracesStatus } = useTraceExporterStatus()
  const { mutateAsync: toggleTracesEndpoint } = useToggleTracesEndpoint()
  const isConfigured = hasConfiguredEndpoint(endpoints?.tracesEndpoint)
  const isEnabled = Boolean(endpoints?.tracesEndpoint?.enabled) && isConfigured

  const handleStopConfirm = useCallback(async () => {
    await toggleTracesEndpoint(false)
    toast.success(t('stopService.success', { ns: 'otel' }))
  }, [toggleTracesEndpoint, t])
  const handleEnableConfirm = useCallback(async () => {
    await toggleTracesEndpoint(true)
    toast.success(t('enableService.success', { ns: 'otel' }))
  }, [toggleTracesEndpoint, t])
  const toggleButton = !isConfigured
    ? (
      <ParameterConfigDialog isInitial={false} defaultTab='traces'>
        <Button size='sm'>
          {t('dataPush.enablePushService', { ns: 'otel' })}
        </Button>
      </ParameterConfigDialog>
    )
    : isEnabled
      ? (
        <ToggleServiceDialog
          title={t('stopService.titleFor', {
            ns: 'otel',
            target: 'traces',
          })}
          description={t('stopService.descriptionFor', {
            ns: 'otel',
            target: 'traces',
          })}
          onConfirmAction={handleStopConfirm}>
          <Button variant='destructive' size='sm'>
            {t('dataPush.stopPushService', { ns: 'otel' })}
          </Button>
        </ToggleServiceDialog>
      )
      : (
        <ToggleServiceDialog
          title={t('enableService.titleFor', {
            ns: 'otel',
            target: 'traces',
          })}
          description={t('enableService.descriptionFor', {
            ns: 'otel',
            target: 'traces',
          })}
          onConfirmAction={handleEnableConfirm}>
          <Button size='sm'>
            {t('dataPush.enablePushService', { ns: 'otel' })}
          </Button>
        </ToggleServiceDialog>
      )

  return isTracesFetching
    ? <div className='flex h-96 items-center justify-center'>
      <Loading />
    </div>
    : (
      <EndpointStatusCard
        status={tracesStatus}
        endpoint={endpoints?.tracesEndpoint}
        title={t('dataPush.tracesEndpoint', { ns: 'otel' })}
        actions={toggleButton}
      />
    )
}

type LogsProps = {
  endpoints: EndpointReply | null | undefined
}

function Logs({ endpoints }: LogsProps) {
  const { t } = useTranslation()
  const { isPending: isLogsFetching, data: logsStatus } = useLogExporterStatus()
  const { mutateAsync: toggleLogsEndpoint } = useToggleLogsEndpoint()
  const isConfigured = hasConfiguredEndpoint(endpoints?.logsEndpoint)
  const isEnabled = Boolean(endpoints?.logsEndpoint?.enabled) && isConfigured

  const handleStopConfirm = useCallback(async () => {
    await toggleLogsEndpoint(false)
    toast.success(t('stopService.success', { ns: 'otel' }))
  }, [toggleLogsEndpoint, t])
  const handleEnableConfirm = useCallback(async () => {
    await toggleLogsEndpoint(true)
    toast.success(t('enableService.success', { ns: 'otel' }))
  }, [toggleLogsEndpoint, t])
  const toggleButton = !isConfigured
    ? (
      <ParameterConfigDialog isInitial={false} defaultTab='logs'>
        <Button size='sm'>
          {t('dataPush.enablePushService', { ns: 'otel' })}
        </Button>
      </ParameterConfigDialog>
    )
    : isEnabled
      ? (
        <ToggleServiceDialog
          title={t('stopService.titleFor', {
            ns: 'otel',
            target: 'logs',
          })}
          description={t('stopService.descriptionFor', {
            ns: 'otel',
            target: 'logs',
          })}
          onConfirmAction={handleStopConfirm}>
          <Button variant='destructive' size='sm'>
            {t('dataPush.stopPushService', { ns: 'otel' })}
          </Button>
        </ToggleServiceDialog>
      )
      : (
        <ToggleServiceDialog
          title={t('enableService.titleFor', {
            ns: 'otel',
            target: 'logs',
          })}
          description={t('enableService.descriptionFor', {
            ns: 'otel',
            target: 'logs',
          })}
          onConfirmAction={handleEnableConfirm}>
          <Button size='sm'>
            {t('dataPush.enablePushService', { ns: 'otel' })}
          </Button>
        </ToggleServiceDialog>
      )

  return isLogsFetching
    ? <div className='flex h-96 items-center justify-center'>
      <Loading />
    </div>
    : (
      <EndpointStatusCard
        status={logsStatus}
        endpoint={endpoints?.logsEndpoint}
        title={t('dataPush.logsEndpoint', { ns: 'otel' })}
        actions={toggleButton}
      />
    )
}
