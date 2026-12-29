import type { CheckPasswordStatusReply, CurrentUserReply, GetMFAInfoReply, ScimSettings } from '@/server/api/enterprise'
import { LicenseStatusEnum } from '@/types/license'
import { create } from 'zustand'

type GlobalStore = {
  licenseStatus: LicenseStatusEnum
  setLicenseStatus: (licenseStatus: LicenseStatusEnum) => void
  mfa: GetMFAInfoReply
  setMfa: (mfa: GetMFAInfoReply) => void
  scimSettings: ScimSettings
  setScimSettings: (v: ScimSettings) => void
  userInfo?: CurrentUserReply
  setUserInfo: (userInfo: CurrentUserReply | undefined) => void
  passwordStatus: CheckPasswordStatusReply | null
  setPasswordStatus: (v: CheckPasswordStatusReply | null) => void
}

const globalStore = create<GlobalStore>(set => ({
  userInfo: undefined,
  setUserInfo: userInfo => set(() => ({ userInfo })),
  licenseStatus: LicenseStatusEnum.INACTIVE,
  setLicenseStatus: licenseStatus => set(() => ({ licenseStatus })),
  mfa: {
    userEnabled: false,
    userSetup: false,
    globalEnabled: false,
  },
  setMfa: mfa => set(() => ({ mfa })),
  scimSettings: {
    enabled: false,
    lastSyncTime: '',
  },
  setScimSettings: scimSettings => set(() => ({ scimSettings })),
  passwordStatus: null,
  setPasswordStatus: passwordStatus => set(() => ({ passwordStatus })),
}))
export const useGlobalStore = globalStore
