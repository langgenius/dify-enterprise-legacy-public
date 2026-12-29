import getApiPrefix from '@/config'
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME, HOST_CSRF_COOKIE_NAME } from '@/config/constant'
import { downloadLargeFileStream } from '@/lib/utils'
import { toast } from 'sonner'
import Cookies from 'js-cookie'
import { z } from 'zod'

export const ContentType = {
  json: 'application/json',
  stream: 'text/event-stream',
  form: 'application/x-www-form-urlencoded; charset=UTF-8',
  download: 'application/octet-stream', // for download
  upload: 'multipart/form-data', // for upload
}

const baseOptions = {
  method: 'GET',
  mode: 'cors',
  credentials: 'include', // always send cookies、HTTP Basic authentication.
  headers: {
    'Content-Type': ContentType.json,
  },
  redirect: 'follow',
}

type IOtherOptions = {
  bodyStringify?: boolean;
  skipAuthRedirect?: boolean;
  silentError?: boolean;
  silentErrorReasons?: readonly string[];
} & Record<string, any>

const nonEmptyStringSchema = z.string().refine(value => value.trim().length > 0)
const errorCodeSchema = z.union([z.number(), nonEmptyStringSchema])
const errorMetadataSchema = z.record(z.string(), z.string())

const ResponseErrorSchema = z.object({
  code: errorCodeSchema.optional().catch(undefined),
  message: nonEmptyStringSchema.optional().catch(undefined),
  reason: nonEmptyStringSchema.optional().catch(undefined),
  metadata: errorMetadataSchema.optional().catch(undefined),
})

type ResponseError = {
  code: z.infer<typeof errorCodeSchema>
  message: string
  reason?: string
  metadata?: z.infer<typeof errorMetadataSchema>
}

async function parseErrorResponse(res: Response): Promise<ResponseError> {
  const fallbackError: ResponseError = {
    code: res.status,
    message: res.statusText?.trim() || `HTTP ${res.status}`,
  }

  let rawText: string
  try {
    rawText = (await res.text()).trim()
  }
  catch {
    return fallbackError
  }

  if (!rawText)
    return fallbackError

  const contentType = res.headers?.get('content-type')?.toLowerCase() ?? ''
  const mayBeJson = !contentType || contentType.includes('json') || rawText.startsWith('{')
  if (!mayBeJson)
    return fallbackError

  let jsonValue: unknown
  try {
    jsonValue = JSON.parse(rawText)
  }
  catch {
    return fallbackError
  }

  const parsed = ResponseErrorSchema.safeParse(jsonValue)
  if (!parsed.success)
    return fallbackError

  const { code, message, reason, metadata } = parsed.data
  return {
    code: code ?? fallbackError.code,
    message: message ?? reason ?? fallbackError.message,
    ...(reason !== undefined ? { reason } : {}),
    ...(metadata !== undefined ? { metadata } : {}),
  }
}

type FetchOptionType = Omit<RequestInit, 'body'> & {
  params?: Record<string, any>;
  body?: BodyInit | Record<string, any> | null;
}

const baseFetch = async <T>(
  url: string,
  fetchOptions: FetchOptionType,
  { bodyStringify = true, ...otherOptions }: IOtherOptions,
): Promise<T> => {
  const options: Omit<typeof baseOptions, 'headers'> & FetchOptionType = Object.assign(
    {},
    baseOptions,
    fetchOptions,
  )
  options.headers = new Headers(options.headers)

  const getCsrfToken = () => {
    return Cookies.get(CSRF_COOKIE_NAME) || Cookies.get(HOST_CSRF_COOKIE_NAME) || ''
  }
  options.headers.set(CSRF_HEADER_NAME, getCsrfToken())

  let urlWithPrefix = ''
  if (url.startsWith('http')) {
    urlWithPrefix = url
  }
  else {
    const urlPrefix = (getApiPrefix() ?? '').replace(/\/+$/, '')
    const pathPart = url.startsWith('/') ? url : `/${url}`
    urlWithPrefix = `${urlPrefix}${pathPart}`
  }

  const { method, params, body } = options
  // handle query
  if (method === 'GET' && params) {
    const paramsArray: string[] = []
    Object.keys(params).forEach(key =>
      paramsArray.push(`${key}=${encodeURIComponent(params[key])}`),
    )
    if (urlWithPrefix.search(/\?/) === -1)
      urlWithPrefix += `?${paramsArray.join('&')}`
    else urlWithPrefix += `&${paramsArray.join('&')}`

    delete options.params
  }

  if (body && body instanceof FormData) {
    options.body = body
    options.headers.delete('Content-Type')
  }
  else if (body && bodyStringify) {
    options.body = JSON.stringify(body)
  }

  return new Promise((resolve, reject) => {
    (async () => {
      try {
        const res = await globalThis.fetch(urlWithPrefix, options as RequestInit)
        // handle error response status code not in 2xx or 3xx range
        if (!/^(2|3)\d{2}$/.test(String(res.status))) {
          const data = await parseErrorResponse(res)
          // These reasons are handled by the caller with a dialog, so the
          // generic toast is suppressed.
          const dialogReasons = ['DIALOG_ERROR', 'license_over_limit_confirmation_required']
          const silentReason = res.status !== 401 && otherOptions.silentErrorReasons?.includes(data.reason ?? '')
          if (!dialogReasons.includes(data.reason ?? '') && !silentReason) {
            if (!otherOptions.skipAuthRedirect && res.status === 401 && location.pathname === '/') {
              // do nothing
            }
            else if (!otherOptions.skipAuthRedirect && (data.code === 'unauthorized' || res.status === 401) && location.pathname !== '/') {
              window.location.href = '/'
            }
            else if (!otherOptions.silentError) {
              toast.error(data.message)
            }
          }

          reject(data)
          return
        }
        const headers = res.headers
        if (otherOptions.forceDownload || headers?.has('content-disposition')) {
          await downloadLargeFileStream(res, { onProgress: otherOptions.onProgress })
          resolve(null as unknown as T)
          return
        }
        if (headers?.get('content-type')?.startsWith('image/')) {
          resolve(res as unknown as T)
          return
        }

        const json = await res.json()
        resolve(json)
      }
      catch (error) {
        if (!otherOptions.silentError)
          toast.error(error instanceof Error ? error.message : 'network error')
        reject(error)
      }
    })()
  }) as Promise<T>
}

// base request
type RequestType = FetchOptionType & {
  path: string;
  method: string;
  headers?: Record<string, string>;
}

type RequestHandler<T> = (
  request: RequestType,
  meta: {
    service: string;
    method: string;
  },
  options?: Record<string, any>,
) => Promise<T>

export const request = <T>(
  request: RequestType,
  meta: {
    service: string;
    method: string;
  },
  options?: Record<string, any>,
) => {
  const url = `${request.path}`
  return baseFetch(
    url,
    request,
    {
      bodyStringify: false,
      ...options,
    },
  ) as Promise<T>
}
