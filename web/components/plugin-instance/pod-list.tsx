import { useListPluginInstancePods, useRestartPluginInstance, useScalePluginInstance } from '@/services/plugin-manage'
import type { PluginInstanceItem, PluginInstancePodItem, PluginItem } from '@/server/api/plugin_manager'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import { useTranslation } from 'react-i18next'
import { Cpu, HardDrive, MoveDown, MoveUp, Network } from 'lucide-react'
import Loading from '@/components/loading'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { NumberPicker } from './number-picker'
import { useCallback, useState } from 'react'
import { PopConfirm, PopConfirmClose, PopConfirmContent, PopConfirmDescription, PopConfirmFooter, PopConfirmHeader, PopConfirmTitle, PopConfirmTrigger } from '../base/pop-confirm'
import { cn } from '@/lib/utils'
import { bytesToKilobytes } from '@/lib/utils'
import CopyToClipboard from '../copy-to-clipboard'

enum PodStatusEnum {
  RUNNING = 'POD_STATUS_RUNNING',
  PENDING = 'POD_STATUS_PENDING',
  FAILED = 'POD_STATUS_FAILED',
  UNKNOWN = 'POD_STATUS_UNKNOWN',
}

const getPodStatusColor = (status: PodStatusEnum) => {
  switch (status) {
    case PodStatusEnum.RUNNING:
      return cn('bg-green-400 shadow-green-400')
    case PodStatusEnum.PENDING:
      return cn('bg-primary shadow-primary')
    case PodStatusEnum.FAILED:
      return cn('bg-destructive shadow-destructive')
    case PodStatusEnum.UNKNOWN:
      return cn('bg-gray-400 shadow-gray-400')
    default:
      return cn('bg-gray-400 shadow-gray-400')
  }
}

const PercentageProgress = ({ value, max, label, indicatorClassName, icon }: {
  value: number,
  max: number,
  label: string,
  indicatorClassName: string,
  icon: React.ReactNode
}) => {
  const percentage = (value * 100).toFixed(1)
  return (
    <div className='flex items-center justify-between gap-x-2 text-muted-foreground'>
      <div className='flex w-20 shrink-0 items-center justify-start gap-2'>
        {icon}
        <span className='text-2xs'>{label}</span>
      </div>
      <Progress value={value * 100} max={max * 100} indicatorClassName={indicatorClassName} className='h-1 flex-1' />
      <span className='w-12 shrink-0 text-right text-2xs'>{percentage}%</span>
    </div>
  )
}

type PodListProps = {
  pluginInstanceId: NonNullable<PluginInstanceItem['id']>,
  pluginName: NonNullable<PluginItem['pluginName']>
}

const PodListContent = ({ pluginInstanceId, pluginName }: PodListProps) => {
  const { data, isLoading } = useListPluginInstancePods(pluginInstanceId)
  const { t } = useTranslation()
  const { mutateAsync: scalePluginInstance, isPending: isScaling } = useScalePluginInstance(pluginInstanceId)
  const { mutateAsync: restartPluginInstance, isPending: isRestartingPluginInstance } = useRestartPluginInstance()
  const [replicasDraft, setReplicasDraft] = useState<number>()
  const [openRestartConfirm, setOpenRestartConfirm] = useState(false)
  const replicas = replicasDraft ?? data?.replicas ?? 0
  const allPods: PluginInstancePodItem[] = data?.runners ?? []

  const handleRestartPluginInstance = useCallback(async () => {
    await restartPluginInstance({ id: pluginInstanceId })
    setOpenRestartConfirm(false)
  }, [restartPluginInstance, pluginInstanceId])

  const handleConfirmScale = async () => {
    await scalePluginInstance({ replicas })
    setReplicasDraft(undefined)
  }
  if (isLoading)
    return <Loading />

  return (
    <>
      <div className='mb-2 flex items-center justify-between gap-2'>
        <div className='flex items-center gap-x-2'>
          <div className='flex items-center gap-2'>
            <Label className='text-xs'>{t('pod.currentReplicas', { ns: 'pluginManage' })}: </Label>
            <NumberPicker value={data?.replicas ?? 0} min={1} onChange={v => setReplicasDraft(v)} />
          </div>
          {replicas !== data?.replicas
            && <PopConfirm>
              <PopConfirmTrigger asChild>
                <Button size='sm' variant='ghost' className='p-0 select-none' disabled={isScaling} loading={isScaling}>
                  {t('confirm', { ns: 'common' })}
                </Button>
              </PopConfirmTrigger>
              <PopConfirmContent>
                <PopConfirmHeader>
                  <PopConfirmTitle>
                    {t('pluginInstance.scaleTitle', { ns: 'pluginManage' })}
                  </PopConfirmTitle>
                </PopConfirmHeader>
                <PopConfirmDescription>
                  {t('pluginInstance.scaleDescription', {
                    ns: 'pluginManage',
                    replicas,
                    pluginName,
                  })}
                </PopConfirmDescription>
                <p className='text-destructive'>{t('pluginInstance.scaleTips', { ns: 'pluginManage' })}</p>
                <PopConfirmFooter>
                  <PopConfirmClose asChild>
                    <Button variant="outline">{t('cancel', { ns: 'common' })}</Button>
                  </PopConfirmClose>
                  <Button onClick={handleConfirmScale} disabled={isScaling} loading={isScaling}>
                    {t('confirm', { ns: 'common' })}
                  </Button>
                </PopConfirmFooter>
              </PopConfirmContent>
            </PopConfirm>
          }
        </div>
        <PopConfirm open={openRestartConfirm} onOpenChange={setOpenRestartConfirm}>
          <PopConfirmTrigger asChild>
            <Button
              variant='ghost'
              size='sm'
              className='p-0 text-primary select-none'>
              {t('pluginInstance.restart', { ns: 'pluginManage' })}
            </Button>
          </PopConfirmTrigger>
          <PopConfirmContent>
            <PopConfirmHeader>
              <PopConfirmTitle>
                {t('pluginInstance.restartTitle', { ns: 'pluginManage' })}
              </PopConfirmTitle>
            </PopConfirmHeader>
            <PopConfirmDescription>
              {t('pluginInstance.restartDescription', {
                ns: 'pluginManage',
                name: pluginName,
              })}
            </PopConfirmDescription>
            <p className='text-destructive'>{t('pluginInstance.restartTips', { ns: 'pluginManage' })}</p>
            <PopConfirmFooter>
              <PopConfirmClose asChild>
                <Button variant="outline">{t('cancel', { ns: 'common' })}</Button>
              </PopConfirmClose>
              <Button size='sm' onClick={handleRestartPluginInstance} disabled={isRestartingPluginInstance} loading={isRestartingPluginInstance}>
                {t('confirm', { ns: 'common' })}
              </Button>
            </PopConfirmFooter>
          </PopConfirmContent>
        </PopConfirm>
      </div>
      <div className='flex flex-wrap gap-2'>
        {allPods.map((pod, index) => (
          <PodItem key={pod.name || index} pod={pod} index={index} />
        ))}
      </div>
    </>
  )
}

const PodList = (props: PodListProps) => {
  return <PodListContent key={props.pluginInstanceId} {...props} />
}

function PodItem({ pod, index }: {
  pod: PluginInstancePodItem,
  index: number
}) {
  const { t } = useTranslation()
  return <Card key={pod.name || index} className='w-full gap-0 py-0 shadow-none transition-all hover:shadow-xs'>
    <CardHeader className='p-2'>
      <CardTitle>
        <div className='flex items-center gap-2'>
          <div className={cn('inline-flex h-2 w-2 rounded-[2px] shadow-xs', getPodStatusColor(pod.status as PodStatusEnum))} />
          <div className='flex items-center gap-1'>
            <div className='flex items-center gap-1'>
              <span className='text-xs font-medium'>
                {pod.name?.slice(pod.name.length - 8, pod.name.length) ?? ''}
              </span>
              <CopyToClipboard size={12} className='text-muted-foreground' value={pod.name} />
            </div>
            <span className='ml-1 text-2xs font-normal text-muted-foreground'>
              {pod.status === PodStatusEnum.UNKNOWN && t('pod.notInitialized', { ns: 'pluginManage' })}
            </span>
          </div>
        </div>
      </CardTitle>
    </CardHeader>
    <CardContent className='space-y-2 p-2 pt-0'>
      <PercentageProgress
        value={pod.cpuUsagePercentage ?? 0}
        max={1}
        label={t('pod.cpu', { ns: 'pluginManage' })}
        indicatorClassName='bg-primary'
        icon={<Cpu className='h-3 w-3' />}
      />
      <PercentageProgress
        value={pod.memoryUsagePercentage ?? 0}
        max={1}
        label={t('pod.memory', { ns: 'pluginManage' })}
        indicatorClassName='bg-purple-500'
        icon={<HardDrive className='h-3 w-3' />}
      />
      <div className='flex items-center'>
        <div className='flex items-center gap-2'>
          <Network className='h-3 w-3 text-muted-foreground' />
          <span className='text-2xs text-muted-foreground'>{t('pod.network', { ns: 'pluginManage' })}</span>
        </div>
        <div className='flex items-center gap-4 pl-6'>
          <div className='flex items-center gap-1.5'>
            <MoveUp className='h-4 w-4 text-primary' strokeWidth={2.5} />
            <span className='text-2xs'>{bytesToKilobytes(pod.networkTx ?? 0).toFixed(2) ?? '0.00'}</span>
            <span className='text-2xs text-muted-foreground'>KB/s</span>
          </div>
          <div className='flex items-center gap-1.5'>
            <MoveDown className='h-4 w-4 text-purple-500' strokeWidth={2.5} />
            <span className='text-2xs'>{bytesToKilobytes(pod.networkRx ?? 0).toFixed(2) ?? '0.00'}</span>
            <span className='text-2xs text-muted-foreground'>KB/s</span>
          </div>
        </div>
      </div>
    </CardContent>
  </Card>
}

export { PodList }
