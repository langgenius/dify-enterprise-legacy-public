'use client'

import { useRouter } from 'next/navigation'
import type { ReactNode } from 'react'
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
import type { Environment } from '@/services/environments'
import { useDeleteEnvironment, useEnvironmentBlockingApps } from '@/services/environments'
import { formatMillicores, requireMillicores } from './cpu'

type DeleteEnvironmentDialogProps = {
  environment: Environment
  open: boolean
  onOpenChange: (open: boolean) => void
}

// The menu item stays clickable even when the environment is occupied: a
// disabled one would hide the reason, and the reason is the whole point. The
// dialog is where the operator learns what is in the way and where to go.
export function DeleteEnvironmentDialog({ environment, open, onOpenChange }: DeleteEnvironmentDialogProps) {
  const { t } = useTranslation('environment')
  const router = useRouter()
  const deleteEnvironment = useDeleteEnvironment()
  const blocking = useEnvironmentBlockingApps(environment.id ?? '', open)

  const title = t('delete.title', { name: environment.displayName })
  const undeployRequiredCount = blocking.data?.undeployRequiredCount ?? 0
  const stoppingCount = blocking.data?.stoppingCount ?? 0
  const blockingCount = undeployRequiredCount + stoppingCount
  const showBlockers = !blocking.isPending && !blocking.isError && blockingCount > 0
  const canDelete = !blocking.isPending && !blocking.isError && blockingCount === 0

  const handleDelete = async () => {
    if (!environment.id)
      return
    try {
      await deleteEnvironment.mutateAsync(environment.id)
      toast.success(t('toast.deleted'))
      onOpenChange(false)
    }
    catch {
      // The transport already toasted the server's own message.
    }
  }

  const handleViewApps = () => {
    onOpenChange(false)
    router.push(`/dashboard/environments/${environment.id}`)
  }

  let description = t('delete.question')
  if (blocking.isPending)
    description = t('delete.checking')
  else if (blocking.isError)
    description = t('delete.checkFailed')
  else if (undeployRequiredCount > 0)
    description = t('delete.blocked', { count: undeployRequiredCount })
  else if (stoppingCount > 0)
    description = t('delete.stopping', { count: stoppingCount })

  let body: ReactNode = null
  if (showBlockers) {
    body = <p className="text-sm text-muted-foreground">{blocking.data?.names.join(', ')}</p>
  }
  else if (canDelete) {
    body = (
      <p className="text-sm text-destructive">
        {t('delete.warning', { cpu: formatMillicores(requireMillicores(environment.cpuPoolMillicores, 'environment.cpuPoolMillicores', 100)) })}
      </p>
    )
  }

  let action: ReactNode = null
  if (!blocking.isPending && blocking.isError) {
    action = (
      <Button variant="outline" onClick={() => blocking.refetch()}>
        {t('actions.retry')}
      </Button>
    )
  }
  else if (showBlockers) {
    action = (
      <Button onClick={handleViewApps}>
        {t('delete.viewApps')}
      </Button>
    )
  }
  else if (canDelete) {
    action = (
      <Button
        variant="destructive"
        disabled={deleteEnvironment.isPending}
        loading={deleteEnvironment.isPending}
        onClick={handleDelete}
      >
        {t('delete.confirm')}
      </Button>
    )
  }

  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        {body}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={deleteEnvironment.isPending}>
            {t('cancel', { ns: 'common' })}
          </AlertDialogCancel>
          {action}
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
