'use client'
import useLoginStore, { LoginFormType } from '@/context/login-store'
import Loading from '@/components/loading'
import { useGetMFAInfo } from '@/services/mfa'
import { usePathname, useRouter } from 'next/navigation'
import { type FC, type PropsWithChildren, useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useGlobalStore } from '@/context/global-context'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from './ui/dialog'
import CountDownButton from './base/count-down-button'
import { Button } from './ui/button'
import { useGetSCIMSettings } from '@/services/scim'
import { useCheckPasswordStatus, useCurrentUser } from '@/services/auth'
import { toast } from 'sonner'
import { useLicenseStatus } from '@/services/license'
import { LicenseStatusEnum } from '@/types/license'
import ActiveLicenseForm from '@/app/(dashboard)/dashboard/license/components/active-license-form'

const GlobalStoreProvider: FC<PropsWithChildren> = (props) => {
  const router = useRouter()
  const pathname = usePathname()
  const { t } = useTranslation()
  const { isLoading: isGettingUserInfo, data: userInfo } = useCurrentUser()
  const { isLoading: isGettingMFAInfo, data: mfaInfo } = useGetMFAInfo()
  const { isLoading: isCheckingPasswordStatus, data: passwordStatus } = useCheckPasswordStatus()
  const { isLoading, data: scimConfig } = useGetSCIMSettings()
  const { isLoading: isGettingLicenseStatus, data: licenseStatus } = useLicenseStatus()

  const [open, setOpen] = useState(true)
  const setFormType = useLoginStore(s => s.setFormType)
  const setMFAInfo = useGlobalStore(s => s.setMfa)
  const setScimSettings = useGlobalStore(s => s.setScimSettings)
  const setUserInfo = useGlobalStore(s => s.setUserInfo)
  const setPasswordStatus = useGlobalStore(s => s.setPasswordStatus)
  const setLicenseStatus = useGlobalStore(s => s.setLicenseStatus)

  const handleConfirm = useCallback(() => {
    setOpen(false)
    setFormType(LoginFormType.BIND_AUTHENTICATOR)
    router.replace('/')
  }, [router, setFormType])
  useEffect(() => {
    mfaInfo && setMFAInfo(mfaInfo)
    scimConfig && setScimSettings(scimConfig)
  }, [mfaInfo, setMFAInfo, scimConfig, setScimSettings])

  useEffect(() => {
    setUserInfo(userInfo)
  }, [setUserInfo, userInfo])

  useEffect(() => {
    setPasswordStatus(passwordStatus ?? null)
  }, [passwordStatus, setPasswordStatus])

  useEffect(() => {
    if (!licenseStatus) {
      setLicenseStatus(LicenseStatusEnum.INACTIVE)
      return
    }
    setLicenseStatus(licenseStatus.status! as LicenseStatusEnum)
  }, [licenseStatus, setLicenseStatus])

  if (isGettingMFAInfo || isLoading || !mfaInfo || isGettingUserInfo || isCheckingPasswordStatus || isGettingLicenseStatus) {
    return <div className="fixed inset-0 top-0 right-0 bottom-0 left-0 z-30 flex items-center justify-center bg-white">
      <Loading />
    </div>
  }
  if (mfaInfo?.globalEnabled && !mfaInfo?.userSetup) {
    return <Dialog open={open}>
      <DialogContent>
        <DialogTitle>{t('warning', { ns: 'common' })}</DialogTitle>
        <DialogDescription />
        <p className='system-sm text-muted-foreground'>{t('globalEnabledTip', { ns: 'accountSecurity' })}</p>
        <DialogFooter>
          <Button onClick={handleConfirm}>{t('confirm', { ns: 'common' })}(<CountDownButton enabled leftTime={10000} onEnd={() => {
            handleConfirm()
          }} />)</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  }
  if (
    (licenseStatus?.status === LicenseStatusEnum.EXPIRED
      || licenseStatus?.status === LicenseStatusEnum.INACTIVE
      || licenseStatus?.status === LicenseStatusEnum.LOST)
    && pathname !== '/dashboard/license') {
    return <Dialog open={true} onOpenChange={() => {
      router.refresh()
    }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('add.title', { ns: 'license' })}</DialogTitle>
          <DialogDescription>{t('add.description', { ns: 'license' })}</DialogDescription>
        </DialogHeader>
        <ActiveLicenseForm onSubmit={() => {
          router.refresh()
        }} onCancel={() => {
          router.refresh()
        }} />
      </DialogContent>
    </Dialog >
  }

  if (passwordStatus?.requirePasswordChange && pathname !== '/dashboard/account-security/password') {
    toast.warning(passwordStatus.message)
    router.replace('/dashboard/account-security/password')
    return props.children
  }
  return props.children
}
export default GlobalStoreProvider
