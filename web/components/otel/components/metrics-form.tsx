'use client'

import { useEffect, useRef, useState } from 'react'
import { useForm, useStore } from '@tanstack/react-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { useTestConnectionForMetrics, useUpdateMetricsEndpoint } from '@/services/otel'
import { ConfirmDialogs, type ConfirmType } from './confirm-dialogs'
import { createEndpointFormSchema } from './schema'
import { formValuesToPayload } from './utils'
import type { EndpointFormValues } from './types'
import EndpointForm from './endpoint-form'
import { DialogClose, DialogFooter } from '@/components/ui/dialog'
import type { OtelExporterEndpoint } from '@/server/api/enterprise'

type MetricsFormProps = {
  initialValues: EndpointFormValues
  originalEndpoint?: OtelExporterEndpoint
  onFormUpdateAction: (isDirty: boolean) => void
  onSubmitAction: () => void
}

export function MetricsForm({
  initialValues,
  originalEndpoint,
  onSubmitAction,
  onFormUpdateAction,
}: MetricsFormProps) {
  const { t } = useTranslation()
  const { mutateAsync: updateMetricsEndpoint, isPending: isUpdateMetricsPending } = useUpdateMetricsEndpoint()
  const { mutateAsync: testConnection, isPending: isTestPending } = useTestConnectionForMetrics()

  const formSchema = createEndpointFormSchema(t)

  const [confirmState, setConfirmState] = useState<{
    isOpen: boolean;
    type: ConfirmType
  }>({
    isOpen: false,
    type: 'save',
  })

  const form = useForm({
    validators: {
      onSubmit: formSchema,
    },
    defaultValues: initialValues,
    onSubmit: async ({ value, meta }) => {
      const action = (meta as { action: 'test' | 'save' }).action
      if (action === 'test') {
        const res = await testConnection(formValuesToPayload(value, true, originalEndpoint))
        if (res?.success)
          toast.success(t('parameterConfig.testSuccess', { ns: 'otel' }))
        else
          toast.error(res?.error ?? 'Test failed')
        return
      }
      if (action === 'save') {
        const isEndpointChange = initialValues.endpoint !== undefined && value.endpoint !== initialValues.endpoint
        setConfirmState({
          isOpen: true,
          type: isEndpointChange ? 'changeEndpoint' : 'save',
        })
      }
    },
  })

  const initialValuesRef = useRef(initialValues)
  const formValues = useStore(form.store, s => s.values)
  const isDirty = JSON.stringify(formValues) !== JSON.stringify(initialValuesRef.current)
  useEffect(() => {
    onFormUpdateAction(isDirty)
  }, [isDirty, onFormUpdateAction])

  const handleConfirmSave = async () => {
    try {
      const value = form.state.values
      await updateMetricsEndpoint(formValuesToPayload(value, true, originalEndpoint))
      onSubmitAction()
      toast.success(t('parameterConfig.saveSuccess', { ns: 'otel' }))
    }
    catch { }
    finally {
      setConfirmState(prev => ({
        ...prev,
        isOpen: false,
      }))
    }
  }

  return (
    <>
      <form onSubmit={(e) => {
        e.preventDefault()
      }}>
        <div className='mb-4'>
          <EndpointForm
            form={form}
          />
        </div>

        <form.Subscribe
          selector={state => ({
            canSubmit: state.canSubmit,
            isSubmitting: state.isSubmitting,
          })}
        >
          {({ canSubmit, isSubmitting }) => (
            <DialogFooter>
              <DialogClose asChild>
                <Button type='button' variant='outline'>
                  {t('parameterConfig.cancel', { ns: 'otel' })}
                </Button>
              </DialogClose>
              <Button
                type='submit'
                variant='secondary'
                loading={isTestPending}
                disabled={!canSubmit || isTestPending}
                onClick={() => {
                  form.handleSubmit({ action: 'test' })
                }}
              >
                {t('parameterConfig.testConnectivity', { ns: 'otel' })}
              </Button>
              <Button
                type='submit'
                loading={isUpdateMetricsPending}
                disabled={isSubmitting || isUpdateMetricsPending}
                onClick={() => {
                  form.handleSubmit({ action: 'save' })
                }}
              >
                {t('parameterConfig.saveConfig', { ns: 'otel' })}
              </Button>
            </DialogFooter>
          )}
        </form.Subscribe>
      </form>

      <ConfirmDialogs
        isOpen={confirmState.isOpen}
        type={confirmState.type}
        onClose={() => setConfirmState(prev => ({
          ...prev,
          isOpen: false,
        }))}
        onConfirm={handleConfirmSave}
        isPending={isUpdateMetricsPending}
      />
    </>
  )
}
