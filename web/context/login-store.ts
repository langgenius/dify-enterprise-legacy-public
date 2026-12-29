import { create } from 'zustand'

export enum LoginFormType {
  SIGNIN = 'signin',
  MFA = 'mfa',
  BACKUP_CODE = 'backup_code',
  BIND_AUTHENTICATOR = 'bind_authenticator',
}

type LoginPageState = {
  formType: LoginFormType
  setFormType: (formType: LoginFormType) => void
}

const useLoginStore = create<LoginPageState>(set => ({
  formType: LoginFormType.SIGNIN,
  setFormType: (formType: LoginFormType) => set({ formType }),
}))
export default useLoginStore
