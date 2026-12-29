import { Button } from '@/components/ui/button'
import { VariableIcon } from 'lucide-react'
import { useCreateOrUpdateGlobalEnv, useDeleteGlobalEnv, useListGlobalEnv } from '@/services/plugin-manage'
import { EnvList } from '@/components/plugin-instance/env-list'
import { useTranslation } from 'react-i18next'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'

export const GlobalEnvModal = () => {
  const { t } = useTranslation()
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant='secondary'><VariableIcon className='h-4 w-4' />{t('globalEnvVariables', { ns: 'pluginManage' })}</Button>
      </PopoverTrigger>
      <PopoverContent className='w-lg'>
        <div>
          <h4 className="mb-2 font-bold tracking-tight">{t('globalEnvVariables', { ns: 'pluginManage' })}</h4>
          <p className="system-sm text-muted-foreground">{t('globalEnvVariablesDescription', { ns: 'pluginManage' })}</p>
        </div>
        <div className='mt-8'>
          <EnvList
            useFetch={useListGlobalEnv}
            useSave={useCreateOrUpdateGlobalEnv}
            useDelete={useDeleteGlobalEnv}
          />
        </div>
      </PopoverContent>
    </Popover>
  )
}
