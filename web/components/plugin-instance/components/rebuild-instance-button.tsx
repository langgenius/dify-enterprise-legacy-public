'use client'

import { useState } from 'react'
import { CircleAlertIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import {
  PopConfirm,
  PopConfirmClose,
  PopConfirmContent,
  PopConfirmDescription,
  PopConfirmFooter,
  PopConfirmHeader,
  PopConfirmTitle,
  PopConfirmTrigger,
} from '@/components/base/pop-confirm'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useReinstallPlugin } from '@/services/plugin-manage'

type RebuildInstanceButtonProps = {
  pluginUniqueIdentifier: string
}

const RebuildInstanceButton = ({ pluginUniqueIdentifier }: RebuildInstanceButtonProps) => {
  const { t } = useTranslation()
  const { mutateAsync: reinstallPlugin, isPending } = useReinstallPlugin()
  const [open, setOpen] = useState(false)

  const handleReinstall = async () => {
    await reinstallPlugin({ pluginUniqueIdentifier })
    toast.success(t('pluginInstance.rebuildSuccess', { ns: 'pluginManage' }))
    setOpen(false)
  }

  return (
    <PopConfirm open={open} onOpenChange={setOpen}>
      <PopConfirmTrigger asChild>
        <Button variant="link" className="flex items-center">
          <Tooltip>
            <TooltipTrigger asChild>
              <CircleAlertIcon className="h-4 w-4" />
            </TooltipTrigger>
            <TooltipContent>
              <p>{t('pluginInstance.rebuildTooltip', { ns: 'pluginManage' })}</p>
            </TooltipContent>
          </Tooltip>
          <span>{t('pluginInstance.rebuild', { ns: 'pluginManage' })}</span>
        </Button>
      </PopConfirmTrigger>
      <PopConfirmContent>
        <PopConfirmHeader>
          <PopConfirmTitle>
            {t('pluginInstance.rebuildTitle', { ns: 'pluginManage' })}
          </PopConfirmTitle>
          <PopConfirmDescription>
            {t('pluginInstance.rebuildDescription', { ns: 'pluginManage' })}
          </PopConfirmDescription>
        </PopConfirmHeader>
        <PopConfirmFooter>
          <PopConfirmClose asChild>
            <Button variant="outline">
              {t('cancel', { ns: 'common' })}
            </Button>
          </PopConfirmClose>
          <Button onClick={handleReinstall} disabled={isPending} loading={isPending}>
            {t('pluginInstance.confirmRebuild', { ns: 'pluginManage' })}
          </Button>
        </PopConfirmFooter>
      </PopConfirmContent>
    </PopConfirm>
  )
}

export default RebuildInstanceButton
