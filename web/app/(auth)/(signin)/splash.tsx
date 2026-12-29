'use client'
import Loading from '@/components/loading'
import useLoginStore, { LoginFormType } from '@/context/login-store'
import { useLoginStatus, useManualCheckPasswordStatus } from '@/services/auth'
import Link from 'next/link'
import { useRouter, useSearchParams } from 'next/navigation'
import type { ReactNode } from 'react'
import { memo, useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

type SplashPageProps = {
  children: ReactNode
}

const SplashPage = (props: SplashPageProps) => {
  const { t } = useTranslation()
  const params = useSearchParams()
  const router = useRouter()
  const setFormType = useLoginStore(s => s.setFormType)
  const formType = useLoginStore(s => s.formType)
  const { isLoading, data: isLoggedInfo } = useLoginStatus()
  const { isPending: isCheckingPasswordStatus, mutateAsync: checkPasswordStatus } = useManualCheckPasswordStatus()

  const isSSOLogin = params.has('mfa_required') && params.has('mfa_setup')
  const isLoggedIn = !!isLoggedInfo?.logged_in

  useEffect(() => {
    (async () => {
      try {
        if (params.has('message'))
          return
        const mfaRequired = params.get('mfa_required') === 'true'
        const mfaSetup = params.get('mfa_setup') === 'true'
        if (mfaRequired) {
          if (mfaSetup)
            setFormType(LoginFormType.MFA)
          else
            setFormType(LoginFormType.BIND_AUTHENTICATOR)
        }
        else {
          if (isSSOLogin) {
            const ret = await checkPasswordStatus()
            if (ret.daysToExpire && ret.daysToExpire > 0 && ret.daysToExpire <= 7) {
              toast.warning(t('passwordExpireTip', {
                ns: 'passwordPolicy',
                count: ret.daysToExpire,
              }))
            }
          }
          if (isLoggedIn)
            router.replace('/dashboard')
        }
      }
      catch (error) { console.error(error) }
    })()
  }, [params, router, setFormType, isLoggedIn, checkPasswordStatus, t, isSSOLogin])
  if (isLoading || isLoggedIn || isCheckingPasswordStatus || (isSSOLogin && formType === LoginFormType.SIGNIN))
    return <Loading />

  if (params.has('message')) {
    return <div className="max-w-[480px]">
      <p className="font-semibold">Oops something went wrong.</p>
      <p className="my-2">{params.get('message')}</p>
      <Link href="/" className="text-blue-500 hover:underline">
        Go back to sign in
      </Link>
    </div>
  }
  return props.children
}
export default memo(SplashPage)
