import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { licenseClient } from '.'
import type { UpdateLicenseReq, UpdateOfflineLicenseReq } from '../server/api/enterprise'

export function useLicenseStatus() {
  return useQuery({
    queryKey: ['licenseStatus'],
    queryFn: () => licenseClient.GetLicenseStatus({}),
  })
}

export function useLicense(enabled: boolean = true) {
  return useQuery({
    queryKey: ['license'],
    queryFn: () => licenseClient.GetLicense({}),
    enabled,
  })
}

export function useEnvironmentCPUQuota(enabled: boolean = true) {
  return useLicense(enabled).data?.license?.limits?.environmentCpuQuota
}

export function useUpdateLicense() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['updateLicense'],
    mutationFn: (params: UpdateLicenseReq) => licenseClient.UpdateLicense(params),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['license'] })
      queryClient.invalidateQueries({ queryKey: ['licenseStatus'] })
    },
  })
}

export function useUpdateOfflineCode() {
  return useMutation({
    mutationKey: ['updateOfflineCode'],
    mutationFn: (params: UpdateOfflineLicenseReq) => licenseClient.UpdateOfflineLicense(params),
  })
}

export function useClusterInfo() {
  return useQuery({
    queryKey: ['clusterInfo'],
    queryFn: () => licenseClient.GetClusterInfo({}),
  })
}
