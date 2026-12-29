import { useQuery } from '@tanstack/react-query'
import { enterpriseSystemClient } from '.'

export default function useSystemPublicSettings() {
  return useQuery({
    queryKey: ['systemPublicSettings'],
    queryFn: () => enterpriseSystemClient.GetEnterpriseSystemUserSetting({}),
  })
}
