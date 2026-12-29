import { act, renderHook } from '@testing-library/react'
import { toast } from 'sonner'
import QueryInit from '@/app/query-init'
import { useMFAVerify } from '../mfa'

jest.mock('..', () => ({ mfaClient: {} }))
jest.mock('sonner', () => ({ toast: { error: jest.fn() } }))

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
  jest.clearAllMocks()
})

it.each([
  ['TOTP_CODE', 401, 'Unauthorized', '<html>Unauthorized</html>', 'Unauthorized'],
  ['BACKUP_CODE', 401, '', '', 'HTTP 401'],
  ['TOTP_CODE', 502, 'Bad Gateway', '<html>Bad Gateway</html>', 'Bad Gateway'],
] as const)('reports a %s verification failure (%i) once on the sign-in page', async (codeType, status, statusText, body, message) => {
  globalThis.fetch = jest.fn().mockResolvedValue({
    status,
    statusText,
    headers: new Headers({ 'content-type': 'text/html' }),
    text: async () => body,
  })
  const { result } = renderHook(useMFAVerify, { wrapper: QueryInit })

  await act(async () => {
    await expect(result.current.mutateAsync({
      codeType,
      code: codeType === 'BACKUP_CODE' ? '00000000' : '000000',
    })).rejects.toEqual({
      code: status,
      message,
    })
  })

  expect(toast.error).toHaveBeenCalledTimes(1)
  expect(toast.error).toHaveBeenCalledWith(message)
})
