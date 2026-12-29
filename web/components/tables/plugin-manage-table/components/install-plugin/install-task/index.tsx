import { ServerIcon } from 'lucide-react'
import type { FC } from 'react'
import { memo } from 'react'
import ProgressCircle from './progress-circle'
import { Button } from '@/components/ui/button'
import { useListPluginInstallTasksCounts } from '@/services/plugin-manage'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useTranslation } from 'react-i18next'
import DownloadingIcon from './downloading-icon'

type InstallTaskProps = {
  onClick?: () => void
}

const InstallTask: FC<InstallTaskProps> = ({ onClick }) => {
  const { t } = useTranslation()
  const { data } = useListPluginInstallTasksCounts()
  return <Tooltip>
    <TooltipTrigger asChild>
      <div className='relative' onClick={onClick}>
        {renderButton(data)}
        {renderProgressCircle(data)}
      </div>
    </TooltipTrigger>
    <TooltipContent>
      <span>{t('installTask.tooltip', {
        ns: 'pluginManage',
        failedCount: data.failedCount,
        installingCount: data.installingCount,
      })}</span>
    </TooltipContent>
  </Tooltip>
}
export default memo(InstallTask)

type RenderTasksProps = {
  failedCount: number
  installingCount: number
}

function renderButton(props: RenderTasksProps) {
  if (props.installingCount > 0) {
    return <Button variant='outline' className='h-8 w-8'>
      <DownloadingIcon />
    </Button>
  }
  if (props.failedCount > 0) {
    return <Button variant='outline' className='h-8 w-8 border-components-progress-error-border bg-components-progress-error-bg'>
      <ServerIcon className='h-4 w-4' />
    </Button>
  }
  return <Button variant='outline' className='h-8 w-8'>
    <ServerIcon className='h-4 w-4' />
  </Button>
}

function renderProgressCircle(props: RenderTasksProps) {
  if (props.installingCount > 0) {
    return <ProgressCircle
      className='absolute -top-1 -right-1'
      size={10} />
  }
  if (props.failedCount > 0) {
    return <ProgressCircle
      className='absolute -top-1 -right-1'
      circleFillColor='fill-components-progress-error-bg'
      circleStrokeColor='stroke-components-progress-error-border'
      sectorFillColor='fill-components-progress-error-progress'
      size={10} />
  }
  return null
}
