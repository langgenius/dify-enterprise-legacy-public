'use client'

import { useMemo, useState } from 'react'
import { MoreHorizontal, RefreshCcw, RotateCcw, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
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
import { cn } from '@/lib/utils'
import { useDeletePluginInstance, useRestartPluginInstance, useRollbackPluginInstance } from '@/services/plugin-manage'
import { usePluginManageStore } from '@/components/tables/plugin-manage-table/store'

type InstanceAction = 'restart' | 'rollback' | 'delete'

type CellActionsProps = {
  instanceId?: string
  status?: string
}

const CellActions = ({ instanceId, status }: CellActionsProps) => {
  const { t } = useTranslation()
  const [menuOpen, setMenuOpen] = useState(false)
  const [confirmAction, setConfirmAction] = useState<InstanceAction | null>(null)
  const currentInstanceId = usePluginManageStore(s => s.plugin?.activeInstance?.id)
  const { isPending: isRollingBack, mutateAsync: rollbackPluginInstance } = useRollbackPluginInstance()
  const { isPending: isDeleting, mutateAsync: deletePluginInstance } = useDeletePluginInstance()
  const { isPending: isRestarting, mutateAsync: restartPluginInstance } = useRestartPluginInstance()

  const actionConfigs = useMemo(() => ({
    restart: {
      icon: RefreshCcw,
      label: t('pluginInstance.restart', { ns: 'pluginManage' }),
      title: t('pluginInstance.confirmRestartTitle', { ns: 'pluginManage' }),
      description: t('pluginInstance.confirmRestartDescription', { ns: 'pluginManage' }),
      tips: t('pluginInstance.confirmRestartTips', { ns: 'pluginManage' }),
    },
    rollback: {
      icon: RotateCcw,
      label: t('pluginInstance.rollback', { ns: 'pluginManage' }),
      title: t('pluginInstance.confirmRollbackTitle', { ns: 'pluginManage' }),
      description: t('pluginInstance.confirmRollbackDescription', { ns: 'pluginManage' }),
      tips: t('pluginInstance.confirmRollbackTips', { ns: 'pluginManage' }),
    },
    delete: {
      icon: Trash2,
      label: t('pluginInstance.delete', { ns: 'pluginManage' }),
      title: t('pluginInstance.confirmDeleteTitle', { ns: 'pluginManage' }),
      description: t('pluginInstance.confirmDeleteDescription', { ns: 'pluginManage' }),
      tips: t('pluginInstance.confirmDeleteTips', { ns: 'pluginManage' }),
    },
  } satisfies Record<InstanceAction, {
    icon: typeof RefreshCcw
    label: string
    title: string
    description: string
    tips: string
  }>), [t])

  const handleSelect = (action: InstanceAction) => {
    setConfirmAction(action)
  }

  const handleConfirm = async () => {
    try {
      if (!confirmAction)
        return
      if (confirmAction === 'restart') {
        await restartPluginInstance({ id: instanceId })
      }
      else if (confirmAction === 'rollback') {
        await rollbackPluginInstance({
          instanceId,
        })
      }
      else if (confirmAction === 'delete') {
        await deletePluginInstance({ id: instanceId })
      }

      setConfirmAction(null)
      setMenuOpen(false)
    }
    catch (error) {
      console.error(error)
    }
  }

  return (
    <DropdownMenu
      open={menuOpen}
      onOpenChange={(open) => {
        setMenuOpen(open)
        if (open)
          setConfirmAction(null)
      }}
    >
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" className="h-8 w-8 p-0">
          <span className="sr-only">{t('pluginInstance.actions', { ns: 'pluginManage' })}</span>
          <MoreHorizontal className="h-4 w-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end"
        onPointerDownOutside={(event) => {
          confirmAction !== null && event.preventDefault()
        }}
        onInteractOutside={(event) => {
          confirmAction !== null && event.preventDefault()
        }}
        onFocusOutside={(event) => {
          confirmAction !== null && event.preventDefault()
        }}
      >
        {(Object.keys(actionConfigs) as InstanceAction[]).map((action) => {
          const isCurrentInstance = currentInstanceId === instanceId
          const Icon = actionConfigs[action].icon
          let isDisabled = false
          if (action === 'delete' && isCurrentInstance)
            isDisabled = true
          else if (action === 'rollback' && (status !== 'PLUGIN_INSTANCE_STATUS_RUNNING' || isCurrentInstance))
            isDisabled = true

          return (
            <PopConfirm key={action} open={confirmAction === action} onOpenChange={(v) => {
              if (!v)
                setConfirmAction(null)
            }}>
              <PopConfirmTrigger asChild>
                <DropdownMenuItem
                  disabled={isDisabled}
                  onSelect={(event) => {
                    event.preventDefault()
                    handleSelect(action)
                  }}
                  className={cn(
                    action === 'delete' && 'text-destructive hover:text-destructive focus:text-destructive',
                    isDisabled && 'cursor-not-allowed',
                  )}
                >
                  <Icon className="mr-2 h-4 w-4" />
                  <span>{actionConfigs[action].label}</span>
                </DropdownMenuItem>
              </PopConfirmTrigger>
              <PopConfirmContent onPointerDownOutside={() => {
                setConfirmAction(null)
              }} onInteractOutside={(event) => {
                event.preventDefault()
              }}>
                <PopConfirmHeader>
                  <PopConfirmTitle>
                    {actionConfigs[action].title}
                  </PopConfirmTitle>
                  <PopConfirmDescription>
                    {actionConfigs[action].description}
                  </PopConfirmDescription>
                </PopConfirmHeader>
                {actionConfigs[action].tips && <p className='text-destructive'>{actionConfigs[action].tips}</p>}
                <PopConfirmFooter>
                  <PopConfirmClose asChild>
                    <Button variant="outline">
                      {t('cancel', { ns: 'common' })}
                    </Button>
                  </PopConfirmClose>
                  <Button onClick={handleConfirm} disabled={isRollingBack || isDeleting || isRestarting} loading={isRollingBack || isDeleting || isRestarting}>
                    {actionConfigs[action].label}
                  </Button>
                </PopConfirmFooter>
              </PopConfirmContent>
            </PopConfirm>
          )
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export default CellActions
