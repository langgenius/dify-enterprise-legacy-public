import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

import { enterpriseSSOClient } from '.'
import type { AuthSettingsReq, LoginTypesReq, SystemUserSettingReq } from '../server/api/enterprise'

export function useAuthSettings() {
  return useQuery({
    queryKey: ['authSettings'],
    queryFn: () => enterpriseSSOClient.GetAuthSettings({}),
  })
}

export function useUpdateAuthSettings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['updateAuthSettings'],
    mutationFn: (params: AuthSettingsReq) => enterpriseSSOClient.UpdateAuthSettings(params),
    onSuccess: () => {
      return Promise.all([
        queryClient.invalidateQueries({
          queryKey: ['authSettings'],
        }),
        queryClient.invalidateQueries({
          queryKey: ['systemPublicSettings'],
        }),
      ])
    },
  })
}

export function useDeleteAuthSettings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['deleteAuthSettings'],
    mutationFn: (params: Partial<AuthSettingsReq>) => enterpriseSSOClient.DeleteAuthSettings(params as AuthSettingsReq),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ['authSettings'],
      })
      queryClient.invalidateQueries({
        queryKey: ['systemPublicSettings'],
      })
    },
  })
}

export function useLoginTypes() {
  return useQuery({
    queryKey: ['loginTypes'],
    queryFn: () => enterpriseSSOClient.GetLoginTypes({}),
  })
}

export function useUpdateLoginTypes() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['updateLoginTypes'],
    mutationFn: (params: Partial<LoginTypesReq>) => enterpriseSSOClient.UpdateLoginTypes(params as LoginTypesReq),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ['loginTypes'],
      })
    },
  })
}

export function useSystemUserSettings() {
  return useQuery({
    queryKey: ['systemUserSettings'],
    queryFn: () => enterpriseSSOClient.GetSystemUserSetting({}),
  })
}

export function useUpdateSystemUserSettings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['updateSystemUserSettings'],
    mutationFn: (params: SystemUserSettingReq) => enterpriseSSOClient.UpdateSystemUserSetting(params),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ['systemUserSettings'],
      })
    },
  })
}
