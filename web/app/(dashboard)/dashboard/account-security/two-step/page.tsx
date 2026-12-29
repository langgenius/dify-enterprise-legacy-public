'use client'
import BreadCrumb from '@/components/breadcrumb'
import { Button } from '@/components/ui/button'
import { Heading } from '@/components/ui/heading'
import { useGlobalStore } from '@/context/global-context'
import { useMFAGetBackupCodes, useMFAGetNewBackupCodes, useUpdateMFAStatusUser } from '@/services/mfa'
import Link from 'next/link'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import DisabledUserMFADialog from './components/disable-dialog'
import { useCallback } from 'react'
import { useRouter } from 'next/navigation'
import AuthenticatorDropDown from './components/authenticator-dropdown'
import { Separator } from '@/components/ui/separator'
import { Label } from '@/components/ui/label'

export default function AccountSecurityPage() {
  const router = useRouter()
  const breadcrumbItems = [
    {
      title: 'TwoStepVerification',
      link: '/dashboard/account-security/two-step',
    },
  ]
  const { t } = useTranslation()
  const mfaInfo = useGlobalStore(s => s.mfa)
  const { data: backupCodes } = useMFAGetBackupCodes()
  const { isPending: isGettingNewBackupCodes, mutateAsync: getNewBackupCodes } = useMFAGetNewBackupCodes()
  const { isPending, mutateAsync: updateMFAStatusUser } = useUpdateMFAStatusUser()

  const handleEnable = useCallback(() => {
    if (!mfaInfo.userSetup) {
      toast.warning(t('authenticator.enableTip', { ns: 'accountSecurity' }))
      return
    }
    updateMFAStatusUser({ enabled: true }).then(() => {
      toast.success(t('authenticator.enableSuccess', { ns: 'accountSecurity' }))
    })
  }, [mfaInfo.userSetup, t, updateMFAStatusUser])

  const handleGetNewBackupCodes = useCallback(() => {
    getNewBackupCodes().then(() => {
      router.push('./two-step/backup-codes')
    })
  }, [getNewBackupCodes, router])

  return <div className="flex-1 space-y-4 p-4 pt-6 md:p-8">
    <BreadCrumb items={breadcrumbItems} />
    <div className="flex items-start justify-between">
      <Heading
        title={t('twoStep.title', { ns: 'accountSecurity' })}
        description={t('twoStep.description', { ns: 'accountSecurity' })}
      />
      <div className='flex w-32 shrink-0 items-center justify-end'>
        {
          mfaInfo.userEnabled
            ? <DisabledUserMFADialog />
            : <Button disabled={isPending} variant='default' onClick={handleEnable}>{t('twoStep.enableBtn', { ns: 'accountSecurity' })}</Button>
        }
      </div>
    </div>
    <Separator />
    <div className='mt-2'>
      <h2 className='font-bold'>{t('methods', { ns: 'accountSecurity' })}</h2>
      <div className='mt-4 flex items-center justify-between rounded-md border p-4'>
        <div>
          <Label>{t('authenticator.title', { ns: 'accountSecurity' })}</Label>
          <p className='system-sm text-muted-foreground'>{t('authenticator.description', { ns: 'accountSecurity' })}</p>
        </div>
        {
          mfaInfo.userSetup
            ? <div className='flex items-center'>
              <div className='mr-2 size-1.5 rounded-full bg-green-500'></div>
              <p className='mr-2 system-sm'>{t('authenticator.configured', { ns: 'accountSecurity' })}</p>
              <AuthenticatorDropDown />
            </div>
            : <div className='flex items-center'>
              <div className='mr-2 size-1.5 rounded-full bg-gray-500'></div>
              <p className='system-sm text-muted-foreground'>{t('authenticator.notConfigured', { ns: 'accountSecurity' })}</p>
              <Link href='./two-step/config' className='px-4 system-sm text-primary'>{t('authenticator.config', { ns: 'accountSecurity' })}</Link>
            </div>}
      </div>
      {mfaInfo.userSetup && <div className='mt-4 flex items-center justify-between rounded-md border p-4'>
        <div>
          <Label>{t('backupCode.title', { ns: 'accountSecurity' })}</Label>
          <p className='system-sm text-muted-foreground'>{t('backupCode.description', { ns: 'accountSecurity' })}</p>
        </div>
        <div className='flex items-center'>
          {
            backupCodes?.codes?.length
              ? <div className='flex items-center gap-2'>
                <p className='text-xs text-green-500'>{t('backupCode.available', {
                  ns: 'accountSecurity',
                  count: backupCodes.validCounts,
                })}</p>
                <Link href="./two-step/backup-codes" className='system-sm text-primary'>{t('backupCode.view', { ns: 'accountSecurity' })}</Link>
              </div>
              : <div className='flex items-center'>
                <p className='system-sm text-muted-foreground'>{t('backupCode.notGenerated', { ns: 'accountSecurity' })}</p>
                <Button disabled={isGettingNewBackupCodes} variant='link' onClick={handleGetNewBackupCodes}>{t('backupCode.config', { ns: 'accountSecurity' })}</Button>
              </div>
          }
        </div>
      </div>}
    </div>
  </div>
}
