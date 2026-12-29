'use client'

import { Trans, useTranslation } from 'react-i18next'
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
import type { EnvironmentDeployedApp } from '@/services/environments'
import { useUndeployEnvironmentApp } from '@/services/environments'

type UndeployAppDialogProps = {
  environmentId: string
  environmentName: string
  app: EnvironmentDeployedApp | undefined
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function UndeployAppDialog({ environmentId, environmentName, app, open, onOpenChange }: UndeployAppDialogProps) {
  const { t } = useTranslation('environment')
  const undeploy = useUndeployEnvironmentApp()

  const handleUndeploy = async () => {
    if (!app?.deploymentId)
      return
    try {
      await undeploy.mutateAsync({
        environmentId,
        deploymentId: app.deploymentId,
      })
      toast.success(t('toast.undeployStarted'))
      onOpenChange(false)
    }
    catch {
      // The transport already toasted the server's own message.
    }
  }

  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('undeploy.title', { name: app?.app?.displayName ?? '' })}</AlertDialogTitle>
          <AlertDialogDescription>
            <Trans
              i18nKey="undeploy.description"
              ns="environment"
              values={{ environment: environmentName }}
              components={{ environment: <strong className="font-semibold text-foreground" /> }}
            />
          </AlertDialogDescription>
        </AlertDialogHeader>
        <div className="space-y-2 text-sm text-muted-foreground">
          <p>{t('undeploy.impact')}</p>
          <p>{t('undeploy.redeploy')}</p>
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={undeploy.isPending}>
            {t('cancel', { ns: 'common' })}
          </AlertDialogCancel>
          <Button
            variant="destructive"
            disabled={undeploy.isPending}
            loading={undeploy.isPending}
            onClick={handleUndeploy}
          >
            {t('undeploy.confirm')}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
