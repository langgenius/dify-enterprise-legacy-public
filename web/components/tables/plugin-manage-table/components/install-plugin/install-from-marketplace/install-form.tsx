'use client'
import { Label } from '@/components/ui/label'
import { useForm } from '@tanstack/react-form'
import SearchPluginFromMarketplace from './search-plugin'
import { Button } from '@/components/ui/button'
import { ChevronDownIcon } from 'lucide-react'
import VersionSelect from './version-select'
import type { ReactElement } from 'react'
import type { FC } from 'react'
import { getPluginIconUrlFromMarketplace, useInstallPlugin } from '@/services/plugin-manage'
import { useTranslation } from 'react-i18next'
import PluginStrategyCheck from '../install-from-local/plugin-strategy-check'
import { toast } from 'sonner'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { z } from 'zod'
import { FieldError } from '@/components/ui/field'

const InstallForm: FC<{
  children: (props: { isSubmitting: boolean }) => ReactElement
  onSubmitted?: () => void
}> = ({ children, onSubmitted }) => {
  const { t } = useTranslation()
  const { isPending, mutateAsync: installPluginFromMarketplace } = useInstallPlugin()
  const schema = z.object({
    pluginId: z.string({ error: t('installPlugin.installFromMarketplace.error.choosePlugin', { ns: 'pluginManage' }) }).trim().min(1, t('installPlugin.installFromMarketplace.error.choosePlugin', { ns: 'pluginManage' })),
    version: z.string({ error: t('installPlugin.installFromMarketplace.error.chooseVersion', { ns: 'pluginManage' }) }).trim().min(1, t('installPlugin.installFromMarketplace.error.chooseVersion', { ns: 'pluginManage' })),
    pluginIcon: z.string().transform(val => (val === '' ? undefined : val)).optional(),
    pluginName: z.string().transform(val => (val === '' ? undefined : val)).optional(),
    checksum: z.string().transform(val => (val === '' ? undefined : val)).optional(),
    category: z.string().transform(val => (val === '' ? undefined : val)).optional(),
  })
  const defaultValues: z.infer<typeof schema> = {
    pluginId: '',
    version: '',
    pluginIcon: undefined,
    pluginName: undefined,
    checksum: undefined,
    category: undefined,
  }
  const Form = useForm({
    validators: {
      onChange: schema,
    },
    defaultValues,
    onSubmit: async ({ value }) => {
      await installPluginFromMarketplace({
        pluginUniqueIdentifier: `${value.pluginId}:${value.version}`,
        source: 'marketplace',
      })
      toast.success(t('installPlugin.installFromMarketplace.success', { ns: 'pluginManage' }))
      onSubmitted?.()
    },
  })
  return <form onSubmit={(e) => {
    e.preventDefault()
    Form.handleSubmit()
  }}>
    <Form.Field name='pluginId' children={(field) => {
      const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
      return <div className='mb-4'>
        <Label className='mb-2'>{t('installPlugin.installFromMarketplace.choosePlugin', { ns: 'pluginManage' })}</Label>
        <SearchPluginFromMarketplace onSelect={(v) => {
          field.handleChange(v.plugin_id)
          Form.setFieldValue('pluginIcon', v.plugin_icon)
          Form.setFieldValue('pluginName', v.name)
          Form.setFieldValue('category', v.verification?.authorized_category ?? null)
          Form.setFieldValue('version', '')
        }}>
          <Button variant='outline' className='flex w-full items-center justify-between px-3 font-normal'>
            {!field.state.value ? <>
              <span>{t('installPlugin.installFromMarketplace.choosePlugin', { ns: 'pluginManage' })}</span>
              <ChevronDownIcon className='h-4 w-4' />
            </> : <div className='flex w-full items-center justify-between'>
              <div className='flex items-center gap-x-2'>
                <Avatar className='h-4 w-4 shrink-0'>
                  <AvatarImage src={getPluginIconUrlFromMarketplace(Form.state.values.pluginId)} alt='plugin avatar' />
                  <AvatarFallback className="h-4 w-4 shrink-0 text-xs uppercase">{Form.state.values.pluginName?.[0]}</AvatarFallback>
                </Avatar>
                <span>{Form.state.values.pluginName}</span>
              </div>
              <div className='flex items-center gap-x-2'>
                <span className='text-sm text-muted-foreground'>{Form.state.values.pluginId}</span>
                <ChevronDownIcon className='h-4 w-4 text-muted-foreground' />
              </div>
            </div>}
          </Button>
        </SearchPluginFromMarketplace>
        {isInvalid && <FieldError className='mt-2' errors={field.state.meta.errors} />}
      </div>
    }} />
    <Form.Subscribe selector={s => ([s.values.pluginId])} children={([pluginId]) => {
      return <Form.Field name='version' children={(field) => {
        const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
        return <div className='mb-4'>
          <Label className='mb-2'>{t('installPlugin.installFromMarketplace.chooseVersion', { ns: 'pluginManage' })}</Label>
          <VersionSelect pluginId={pluginId} value={field.state.value} onValueChange={(v) => {
            field.handleChange(v.version)
            Form.setFieldValue('checksum', v.checksum)
          }} />
          {isInvalid && <FieldError className='mt-2' errors={field.state.meta.errors} />}
        </div>
      }} />
    }} />
    <Form.Subscribe selector={s => s.values.category} children={(category) => {
      return <PluginStrategyCheck category={category} />
    }} />
    <Form.Subscribe selector={s => ([s.isSubmitting])} children={([isSubmitting]) =>
      children({ isSubmitting: isSubmitting || isPending })
    } />
  </form>
}

export default InstallForm
