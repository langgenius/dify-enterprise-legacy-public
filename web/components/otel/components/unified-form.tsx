'use client'

import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type { ConfirmType } from './confirm-dialogs'
import { ConfirmDialogs } from './confirm-dialogs'
import type { EndpointFormValues } from './types'
import EndpointForm from './endpoint-form'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTestOtelConnection, useUpdateAllEndpoints } from '@/services/otel'
import { formValuesToPayload } from './utils'
import { useForm, useStore } from '@tanstack/react-form'
import { DialogClose, DialogFooter } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { createEndpointFormSchema } from './schema'
import type { OtelExporterEndpoint } from '@/server/api/enterprise'

type UnifiedFormProps = {
  initialValues: EndpointFormValues
  originalEndpoint?: OtelExporterEndpoint
  onFormUpdateAction: (isDirty: boolean) => void
  onSubmitAction: () => void
}

export function UnifiedForm({
  initialValues,
  originalEndpoint,
  onFormUpdateAction,
  onSubmitAction,
}: UnifiedFormProps) {
  const { t } = useTranslation()

  const [isOpenConfirmDialog, setIsOpenConfirmDialog] = useState(false)
  const [confirmDialogType, setConfirmDialogType] = useState<ConfirmType>('save')
  const { mutateAsync: updateAllEndpoints, isPending: isUpdateAllPending } = useUpdateAllEndpoints()
  const { mutateAsync: testConnection, isPending: isTestPending } = useTestOtelConnection()

  const formSchema = createEndpointFormSchema(t)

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
        setIsOpenConfirmDialog(true)
        setConfirmDialogType(isEndpointChange ? 'changeEndpoint' : 'save')
      }
    },
  })

  const initialValuesRef = useRef(initialValues)
  const formValues = useStore(form.store, s => s.values)
  const isDirty = JSON.stringify(formValues) !== JSON.stringify(initialValuesRef.current)
  useEffect(() => {
    onFormUpdateAction(isDirty)
  }, [isDirty, onFormUpdateAction])

  const handleConfirmSave = useCallback(async () => {
    try {
      const values = form.state.values
      await updateAllEndpoints(formValuesToPayload(values, true, originalEndpoint))
      toast.success(t('parameterConfig.saveSuccess', { ns: 'otel' }))
      onSubmitAction()
    }
    finally {
      setIsOpenConfirmDialog(false)
      setConfirmDialogType('save')
    }
  }, [form.state.values, t, updateAllEndpoints, onSubmitAction, originalEndpoint])

  return (
    <>
      <form onSubmit={(e) => {
        e.preventDefault()
      }}>
        <div className='mb-4'>
          <EndpointForm form={form} />
        </div>
        <form.Subscribe selector={s => [s.isSubmitting]} children={([isSubmitting]) => {
          return <DialogFooter>
            <DialogClose asChild>
              <Button type='button' variant='outline'>
                {t('parameterConfig.cancel', { ns: 'otel' })}
              </Button>
            </DialogClose>
            <Button
              type='button'
              variant='secondary'
              loading={isTestPending}
              disabled={isTestPending}
              onClick={() => {
                form.handleSubmit({ action: 'test' })
              }}
            >
              {t('parameterConfig.testConnectivity', { ns: 'otel' })}
            </Button>
            <Button
              type='button'
              loading={isUpdateAllPending}
              disabled={isSubmitting || isUpdateAllPending}
              onClick={() => {
                form.handleSubmit({ action: 'save' })
              }}
            >
              {t('parameterConfig.saveConfig', { ns: 'otel' })}
            </Button>
          </DialogFooter>
        }} />
      </form>

      <ConfirmDialogs
        isOpen={isOpenConfirmDialog}
        type={confirmDialogType}
        onClose={() => {
          setIsOpenConfirmDialog(false)
          setConfirmDialogType('save')
        }}
        onConfirm={handleConfirmSave}
        isPending={isUpdateAllPending}
      />
    </>
  )
}
