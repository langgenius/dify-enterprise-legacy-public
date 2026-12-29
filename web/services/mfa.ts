import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { mfaClient } from '.'
import type { MFADownloadBackupCodesSummaryRes, MFAEnrollReq, UpdateMFAStatusReq } from '../server/api/enterprise'
import { request } from './base'

export function useGetMFAInfo() {
  return useQuery({
    queryKey: ['getMFAInfo'],
    queryFn: () => mfaClient.GetMFAInfo({}),
    gcTime: 0,
    staleTime: 0,
  })
}

export function useGetMFAEnrollInfo() {
  return useQuery({
    queryKey: ['getMFAEnrollInfo'],
    queryFn: () => mfaClient.GetMFAEnrollInfo({}),
    gcTime: 0,
    staleTime: 0,
  })
}

export function useMFAEnroll() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (data: MFAEnrollReq) => mfaClient.MFAEnroll(data),
    onSuccess: () => {
      const lastMFAInfo = queryClient.getQueryData(['getMFAInfo'])
      queryClient.setQueryData(['getMFAInfo'], {
        ...(lastMFAInfo ?? {}),
        userSetup: true,
      })
      queryClient.invalidateQueries({ queryKey: ['getMFAInfo'] })
    },
  })
}

export function useMFADelete() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: () => mfaClient.MFAUnenroll({}),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['getMFAInfo'] })
    },
  })
}

export function useMFAModify() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (data: MFAEnrollReq) => mfaClient.MFAModify(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['getMFAInfo'] })
    },
  })
}

export function useMFAVerify() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (data: {
      code: string;
      codeType: string;
    }): Promise<{ token: string }> => {
      return request({
        method: 'POST',
        path: '/v1/dashboard/api/mfa/verify',
        body: JSON.stringify(data),
      }, {
        service: 'EnterpriseMFA',
        method: 'MFAVerify',
      }, { skipAuthRedirect: true })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['getMFAInfo'] })
    },
  })
}

export function useMFAGetBackupCodes() {
  return useQuery({
    queryKey: ['getMFABackupCodes'],
    queryFn: () => mfaClient.MFAGetBackupCodes({}),
  })
}

export function useMFAGetNewBackupCodes() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: () => mfaClient.MFAGetNewBackupCodes({}),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['getMFABackupCodes'] })
    },
  })
}

export function useMFADeleteBackupCodes() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: () => mfaClient.MFADeleteBackupCodes({}),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['getMFABackupCodes'] })
    },
  })
}

export function useMFADownloadBackupCodes() {
  return useMutation({
    mutationFn: () => mfaClient.MFADownloadBackupCodesSummary({}),
    onSuccess: (data: MFADownloadBackupCodesSummaryRes) => {
      if (!data.content)
        return
      const blob = new Blob([atob(data.content)], { type: 'text/plain' })
      const url = window.URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = 'backup_codes.txt'
      a.click()
      window.URL.revokeObjectURL(url)
    },
    onError: (error: Error) => {
      console.error('Error downloading backup codes:', error)
    },
  })
}

export function useUpdateMFAStatusGlobal() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (data: UpdateMFAStatusReq) => mfaClient.UpdateMFAStatusGlobal(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['getMFAInfo'] })
    },
  })
}

export function useUpdateMFAStatusUser() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (data: UpdateMFAStatusReq) => mfaClient.UpdateMFAStatusUser(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['getMFAInfo'] })
    },
  })
}
