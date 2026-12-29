'use client'
import UserAuthForm from './components/user-auth-form'
import MFAAuthForm from './components/mfa-auth-form'
import useLoginStore, { LoginFormType } from '@/context/login-store'
import BackupCodeAuthForm from './components/backup-code-form'
import BindAuthenticatorPage from './components/bind-authenticator'

export default function SignInPage() {
  const formType = useLoginStore(s => s.formType)
  if (formType === LoginFormType.MFA)
    return <MFAAuthForm />
  if (formType === LoginFormType.BACKUP_CODE)
    return <BackupCodeAuthForm />
  if (formType === LoginFormType.BIND_AUTHENTICATOR)
    return <BindAuthenticatorPage />
  return (
    <UserAuthForm />
  )
}
