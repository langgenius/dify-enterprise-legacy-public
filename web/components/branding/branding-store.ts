import { create } from 'zustand'
import type { BrandingInfo } from '@/server/api/enterprise'
import type { DeepRequired } from '@/types/common'

type BrandingForm = {
  submit: () => void,
  reset: () => void
}

type BrandingState = {
  brandingForm: BrandingForm | undefined
  setBrandingForm: (brandingForm: BrandingForm | undefined) => void
  brandingInfo: DeepRequired<BrandingInfo>
  setBrandingInfo: (brandingInfo: DeepRequired<BrandingInfo>) => void
  isInEditMode: boolean
  setIsInEditMode: (isInEditMode: boolean) => void
}

export const useBrandingStore = create<BrandingState>(set => ({
  brandingForm: undefined,
  setBrandingForm: brandingForm => set({ brandingForm }),
  brandingInfo: {
    enabled: false,
    applicationTitle: '',
    loginPageLogo: '',
    favicon: '',
    workspaceLogo: '',
  },
  setBrandingInfo: brandingInfo => set({ brandingInfo }),
  isInEditMode: false,
  setIsInEditMode: isInEditMode => set({ isInEditMode }),
}))
