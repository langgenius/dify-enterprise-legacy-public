import { useMemo } from 'react'
import { StandardTable } from '../base/standard-table'
import { useListPluginInstances } from '@/services/plugin-manage'
import { useTranslation } from 'react-i18next'
import { useDayjs } from '@/hooks/use-dayjs'
import RebuildInstanceButton from './components/rebuild-instance-button'
import { getInstanceColumns } from './columns'
import { Label } from '../ui/label'

const InstanceManage = ({
  instanceId,
  pluginUniqueIdentifier,
  isActive,
}: {
  instanceId: string
  pluginUniqueIdentifier: string
  isActive: boolean
}) => {
  const { t } = useTranslation()
  const dayjs = useDayjs()
  const { data: instanceData, isFetching } = useListPluginInstances(pluginUniqueIdentifier, isActive)
  const data = instanceData?.data ?? []

  const columns = useMemo(
    () =>
      getInstanceColumns({
        t,
        dayjs,
      }),
    [t, dayjs],
  )

  return (
    <>
      <div className="h-full">
        <div className='mb-4 flex items-center justify-between'>
          <Label>
            {t('pluginInstance.list', { ns: 'pluginManage' })}
          </Label>
          <RebuildInstanceButton pluginUniqueIdentifier={pluginUniqueIdentifier} />
        </div>
        <StandardTable
          className="h-full"
          columns={columns}
          loading={isFetching}
          data={data}
          showPagination={false}
        />
      </div>

    </>
  )
}

export default InstanceManage
