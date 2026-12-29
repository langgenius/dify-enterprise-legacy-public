'use client'

import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import type { EnvironmentDeployedApp } from '@/services/environments'
import { useUpdateEnvironmentDeployedAppResources } from '@/services/environments'
import { CpuQuotaField } from './cpu-quota-field'
import { formatMillicores, parseCpuInput, requireMillicores } from './cpu'
import { MaxMemoryField } from './max-memory-field'
import { belowMemoryFloor, parseMaxMemoryMib } from './runner-memory'

type AppResourcesDialogProps = {
  environmentId: string
  environmentCpuPoolMillicores: number
  // What the pool's other occupants hold. The share edited here is checked
  // against the same figure on the server, under the environment's lock.
  cpuHeldByOtherAppsMillicores: number
  app: EnvironmentDeployedApp | undefined
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function AppResourcesDialog({
  environmentId,
  environmentCpuPoolMillicores,
  cpuHeldByOtherAppsMillicores,
  app,
  open,
  onOpenChange,
}: AppResourcesDialogProps) {
  const { t } = useTranslation('environment')
  const updateResources = useUpdateEnvironmentDeployedAppResources()
  const [cpu, setCpu] = useState('')
  const [maxMemory, setMaxMemory] = useState('')
  const [confirming, setConfirming] = useState(false)

  useEffect(() => {
    if (!open)
      return
    setCpu(app?.sizing === undefined
      ? ''
      : formatMillicores(requireMillicores(app.sizing.isolatedCpuMillicores, 'app.sizing.isolatedCpuMillicores', 100)))
    setMaxMemory(app?.sizing?.memory?.maxMib === undefined ? '' : String(app.sizing.memory.maxMib))
    setConfirming(false)
  }, [app, open])

  // The pool can already be oversubscribed: creating a deployment does not take
  // the environment's lock, so the sum of shares can pass the pool without any
  // allocation having been refused.
  const available = Math.max(0, environmentCpuPoolMillicores - cpuHeldByOtherAppsMillicores)
  const cpuMillicores = parseCpuInput(cpu)
  const overPool = cpuMillicores !== undefined && cpuMillicores > available
  const submittable = cpuMillicores !== undefined && !overPool && !belowMemoryFloor(maxMemory, cpuMillicores)

  const handleSave = async () => {
    if (!app?.deploymentId || cpuMillicores === undefined)
      return
    try {
      await updateResources.mutateAsync({
        environmentId,
        deploymentId: app.deploymentId,
        isolatedCpuMillicores: cpuMillicores,
        maxMemoryMib: parseMaxMemoryMib(maxMemory),
      })
      toast.success(t('toast.resourcesUpdated'))
      onOpenChange(false)
    }
    catch {
      // The transport already toasted the server's own message.
    }
    finally {
      setConfirming(false)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="sm:max-w-[640px]">
          <DialogHeader>
            <DialogTitle>{t('resources.title')}</DialogTitle>
          </DialogHeader>

          <div className="grid gap-6 rounded-2xl border p-5 sm:grid-cols-2">
            <CpuQuotaField
              value={cpu}
              onChange={setCpu}
              usedByOtherEnvironmentsMillicores={cpuHeldByOtherAppsMillicores}
              limitMillicores={environmentCpuPoolMillicores}
              maxMillicores={available}
            />
            <MaxMemoryField value={maxMemory} cpuMillicores={cpuMillicores} onChange={setMaxMemory} />
          </div>

          <DialogFooter>
            <Button type="button" variant="secondary" onClick={() => onOpenChange(false)}>
              {t('cancel', { ns: 'common' })}
            </Button>
            <Button disabled={!submittable || updateResources.isPending} onClick={() => setConfirming(true)}>
              {t('save', { ns: 'common' })}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('resources.confirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('resources.confirmQuestion', { name: app?.app?.displayName ?? '' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <p className="text-sm text-muted-foreground">{t('resources.confirmNote')}</p>
          <p className="text-sm text-destructive">{t('resources.confirmWarning')}</p>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={updateResources.isPending}>
              {t('cancel', { ns: 'common' })}
            </AlertDialogCancel>
            <Button
              disabled={updateResources.isPending}
              loading={updateResources.isPending}
              onClick={handleSave}
            >
              {t('save', { ns: 'common' })}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
