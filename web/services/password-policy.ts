import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { enterprisePasswordPolicyClient } from '.'
import type { PasswordPolicyConfig, PasswordStrengthLevel } from '@/server/api/enterprise'

export function useGetPasswordPolicy() {
  return useQuery({
    queryKey: ['password-policy'],
    queryFn: () => enterprisePasswordPolicyClient.GetPasswordPolicy({}),
  })
}

export function useUpdatePasswordPolicy() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['update-password-policy'],
    mutationFn: (data: PasswordPolicyConfig) => {
      return enterprisePasswordPolicyClient.UpdatePasswordPolicy(data)
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: ['password-policy'] })
      queryClient.invalidateQueries({ queryKey: ['checkPasswordStatus'] })
    },
  })
}

export function useCheckPasswordStrength() {
  return useMutation({
    mutationKey: ['checkPasswordStrength'],
    mutationFn: async (password: string): Promise<PasswordStrengthLevel> => {
      try {
        const ret = await enterprisePasswordPolicyClient.GetPasswordStrength({
          password,
        })
        return ret.level ?? 'PASSWORD_STRENGTH_LEVEL_UNSPECIFIED'
      }
      catch (error) {
        console.error(error)
        return 'PASSWORD_STRENGTH_LEVEL_UNSPECIFIED'
      }
    },
  })
}
