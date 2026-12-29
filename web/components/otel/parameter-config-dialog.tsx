'use client'

import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import type { EndpointReply } from '@/services/otel'
import {
  useOtelExporterEndpoints,
} from '@/services/otel'
import Loading from '@/components/loading'
import ConfigModeSelector from './components/config-mode-selector'
import { endpointToFormValues } from './components/utils'
import { DEFAULT_FORM_VALUES } from './components/types'
import type { ConfigMode } from './components/types'
import { UnifiedForm } from './components/unified-form'
import { TracesForm } from './components/traces-form'
import { MetricsForm } from './components/metrics-form'
import { LogsForm } from './components/logs-form'
import { Alert, AlertDescription } from '../ui/alert'

type ParameterConfigTab = 'traces' | 'metrics' | 'logs'

type ParameterConfigDialogProps = {
  isInitial: boolean
  defaultTab?: ParameterConfigTab
  children: React.ReactNode
}

export function ParameterConfigDialog({ isInitial, defaultTab, children }: ParameterConfigDialogProps) {
  const { t } = useTranslation()
  const { data: endpoints, isPending } = useOtelExporterEndpoints(isInitial)
  const [open, setOpen] = useState(false)

  return (
    <Dialog modal open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>{children}</DialogTrigger>
      <DialogContent className='sm:max-w-2xl'>
        <DialogHeader>
          <DialogTitle>{t('parameterConfig.title', { ns: 'otel' })}</DialogTitle>
          <DialogDescription>{t('parameterConfig.description', { ns: 'otel' })}</DialogDescription>
        </DialogHeader>
        {isPending
          ? <Loading />
          : (
            <ParameterConfigContent endpoints={endpoints} defaultTab={defaultTab} onSubmit={(v) => { setOpen(v) }} />
          )}
      </DialogContent>
    </Dialog >
  )
}

type ParameterConfigContentProps = {
  endpoints: EndpointReply | undefined
  defaultTab?: ParameterConfigTab
  onSubmit: (open: boolean) => void
}

function ParameterConfigContent({ endpoints, defaultTab, onSubmit }: ParameterConfigContentProps) {
  const { t } = useTranslation()
  const [isDirty, setIsDirty] = useState(false)

  const mode = endpoints?.mode === 'OTEL_ENDPOINT_MODE_DEDICATED' ? 'separate' : 'unified'
  const [configMode, setConfigMode] = useState<ConfigMode>(defaultTab ? 'separate' : mode)
  const [activeTab, setActiveTab] = useState<ParameterConfigTab>(defaultTab ?? 'traces')

  const unifiedInitialValues = useMemo(() => {
    const referenceEndpoint = endpoints?.metricsEndpoint || endpoints?.tracesEndpoint || endpoints?.logsEndpoint
    return endpointToFormValues(referenceEndpoint)
  }, [endpoints])

  const tracesInitialValues = useMemo(() => {
    if (!endpoints?.tracesEndpoint)
      return DEFAULT_FORM_VALUES
    return endpointToFormValues(endpoints.tracesEndpoint)
  }, [endpoints])

  const metricsInitialValues = useMemo(() => {
    if (!endpoints?.metricsEndpoint)
      return DEFAULT_FORM_VALUES
    return endpointToFormValues(endpoints.metricsEndpoint)
  }, [endpoints])

  const logsInitialValues = useMemo(() => {
    if (!endpoints?.logsEndpoint)
      return DEFAULT_FORM_VALUES
    return endpointToFormValues(endpoints.logsEndpoint)
  }, [endpoints])

  if (!endpoints)
    return null

  return <div className='relative max-h-[60vh] overflow-y-auto pr-4'>
    {isDirty && <Alert className='sticky top-0 my-2 bg-amber-50 text-amber-900 dark:bg-amber-950'>
      <AlertDescription>{t('parameterConfig.formUpdateTip', { ns: 'otel' })}</AlertDescription>
    </Alert>}
    <div className='mb-6'>
      <ConfigModeSelector value={configMode} onChange={(v) => {
        if (isDirty)
          return
        setConfigMode(v)
      }} />
    </div>

    {/* Form Content */}
    {configMode === 'unified'
      ? (
        <UnifiedForm
          key='unified-form'
          originalEndpoint={endpoints?.metricsEndpoint || endpoints?.tracesEndpoint || endpoints?.logsEndpoint}
          initialValues={unifiedInitialValues}
          onFormUpdateAction={(dirty) => {
            setIsDirty(dirty)
          }}
          onSubmitAction={() => {
            onSubmit(false)
          }}
        />
      )
      : (
        <>
          <Tabs value={activeTab} onValueChange={(v) => {
            if (isDirty)
              return

            setActiveTab(v as 'traces' | 'metrics' | 'logs')
          }}>
            <TabsList>
              <TabsTrigger value='traces'>{t('parameterConfig.tracesTab', { ns: 'otel' })}</TabsTrigger>
              <TabsTrigger value='metrics'>{t('parameterConfig.metricsTab', { ns: 'otel' })}</TabsTrigger>
              <TabsTrigger value='logs'>{t('parameterConfig.logsTab', { ns: 'otel' })}</TabsTrigger>
            </TabsList>
            <TabsContent value='traces'>
              <TracesForm
                key='traces-form'
                initialValues={tracesInitialValues}
                originalEndpoint={endpoints?.tracesEndpoint}
                onFormUpdateAction={(dirty) => {
                  setIsDirty(dirty)
                }}
                onSubmitAction={() => onSubmit(false)}
              />
            </TabsContent>
            <TabsContent value='metrics'>
              <MetricsForm
                key='metrics-form'
                initialValues={metricsInitialValues}
                originalEndpoint={endpoints?.metricsEndpoint}
                onFormUpdateAction={(dirty) => {
                  setIsDirty(dirty)
                }}
                onSubmitAction={() => onSubmit(false)}
              />
            </TabsContent>
            <TabsContent value='logs'>
              <LogsForm
                key='logs-form'
                initialValues={logsInitialValues}
                originalEndpoint={endpoints?.logsEndpoint}
                onFormUpdateAction={(dirty) => {
                  setIsDirty(dirty)
                }}
                onSubmitAction={() => onSubmit(false)}
              />
            </TabsContent>
          </Tabs>
        </>
      )}
  </div>
}
