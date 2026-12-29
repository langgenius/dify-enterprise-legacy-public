import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { enterpriseUserClient } from '.'
import type { LoginReq, ResetPasswordReq } from '../server/api/enterprise'
import { request } from './base'
import type { SSOProtocolType } from '@/types/system-settings'

type LoginWithSSOReply = {
  url: string | undefined
  state?: string | undefined
}

export function useLogin() {
  return useMutation({
    mutationKey: ['login'],
    mutationFn: (data: LoginReq): Promise<{
      mfaRequired: boolean,
      mfaSetup: boolean,
      token: string
    }> => {
      return request({
        path: '/v1/dashboard/api/login',
        method: 'POST',
        body: JSON.stringify(data),
      }, {
        service: '',
        method: '',
      })
    },
  })
}

export function useLogout() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['logout'],
    mutationFn: () => request({
      path: '/v1/dashboard/api/logout',
      method: 'POST',
      body: null,
    }, {
      service: '',
      method: '',
    }),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ['systemPublicSettings'],
      })
      queryClient.invalidateQueries({
        queryKey: ['checkPasswordStatus'],
      })
      queryClient.invalidateQueries({
        queryKey: ['userInfo'],
      })
    },
  })
}

const useLoginStatusKey = ['loginStatus']

export function useLoginStatus() {
  return useQuery({
    queryKey: useLoginStatusKey,
    queryFn: async (): Promise<{ logged_in: boolean }> => {
      try {
        await request({
          path: '/v1/dashboard/api/current-user',
          method: 'GET',
          body: null,
        }, {
          service: '',
          method: '',
        })
        return { logged_in: true }
      }
      catch (error) {
        console.error(error)
        return { logged_in: false }
      }
    },
    gcTime: 0,
    staleTime: 0,
  })
}

export function useInvalidLoginStatus() {
  const queryClient = useQueryClient()
  return () => {
    queryClient.invalidateQueries(
      {
        queryKey: useLoginStatusKey,
      },
    )
  }
}

export function useCurrentUser() {
  return useQuery({
    queryKey: ['userInfo'],
    queryFn: () => enterpriseUserClient.CurrentUser({}),
  })
}

export function useCheckPasswordStatus() {
  return useQuery({
    queryKey: ['checkPasswordStatus'],
    queryFn: () => enterpriseUserClient.CheckPasswordStatus({}),
    staleTime: 0,
    gcTime: 0,
  })
}
export function useManualCheckPasswordStatus() {
  return useMutation({
    mutationKey: ['checkPasswordStatusManual'],
    mutationFn: () => enterpriseUserClient.CheckPasswordStatus({}),
  })
}

export function useResetPassword() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['resetPassword'],
    mutationFn: (data: ResetPasswordReq) =>
      enterpriseUserClient.ResetPassword(data),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ['systemPublicSettings'],
      })
    },
  })
}

export function useLoginWithSSO() {
  return useMutation({
    mutationKey: ['loginWithSSO'],
    mutationFn: (protocol: SSOProtocolType): Promise<LoginWithSSOReply> => {
      const url = {
        saml: '/v1/dashboard/sso/saml/login',
        oidc: '/v1/dashboard/sso/oidc/login',
        oauth2: '/v1/dashboard/sso/oauth2/login',
      }[protocol]
      return request<LoginWithSSOReply>({
        path: url,
        method: 'GET',
        body: null,
      }, {
        service: 'auth',
        method: 'loginWithSSO',
      })
    },
  })
}
