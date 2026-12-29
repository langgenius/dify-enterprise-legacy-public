import { type ClassValue, clsx } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

const HIDDEN_VALUE_PLACEHOLDER = '[__HIDDEN__]'

export function shouldUseHiddenValue(v1: string, v2: string) {
  if (v1 === v2)
    return HIDDEN_VALUE_PLACEHOLDER

  return v1
}

type DownloadLargeFileStreamOptions = {
  defaultFilename?: string
  onProgress?: (v: {
    receivedLength: number,
    totalLength: number | null | undefined
  }) => void
}

export async function downloadLargeFileStream(response: Response, { defaultFilename = 'downloaded_file.csv', onProgress }: DownloadLargeFileStreamOptions) {
  try {
    const contentDisposition = response.headers.get('Content-Disposition')
    const filename = contentDisposition
      ? contentDisposition.split('filename=')[1].replace(/"/g, '')
      : defaultFilename
    const contentLength = response.headers.get('Content-Length')
    const totalLength = contentLength ? Number.parseInt(contentLength, 10) : 0
    let receivedLength = 0
    const chunks = []

    const reader = response.body?.getReader()
    if (!reader)
      throw new Error('Response body is not a readable stream.')

    while (true) {
      const { done, value } = await reader.read()

      if (done) {
        onProgress?.({
          receivedLength: 100,
          totalLength: 100,
        })
        break
      }

      chunks.push(value)
      receivedLength += value.length
      onProgress?.({
        receivedLength,
        totalLength,
      })
    }

    const blob = new Blob(chunks, { type: response.headers.get('Content-Type') || 'application/octet-stream' })
    const urlForDownload = URL.createObjectURL(blob)

    const a = document.createElement('a')
    a.href = urlForDownload
    a.download = filename
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
    URL.revokeObjectURL(urlForDownload)
  }
  catch (error) {
    console.error('Error during large file streaming download:', error)
  }
}

export function deepRemoveNullish(value: unknown): unknown {
  if (typeof value !== 'object' || value === null || value === undefined)
    return value

  if (Array.isArray(value)) {
    return value
      .map(item => deepRemoveNullish(item))
      .filter(item => item !== null && item !== undefined && item !== '')
  }

  const newObj: { [key: string]: unknown } = {}
  for (const key in value) {
    if (Object.prototype.hasOwnProperty.call(value, key)) {
      const nestedValue = deepRemoveNullish((value as { [key: string]: unknown })[key])
      if (nestedValue !== null && nestedValue !== undefined && nestedValue !== '')
        newObj[key] = nestedValue
    }
  }

  return newObj
}

export function bytesToMegabytes(bytes: number): number {
  return bytes / 1024 / 1024
}

export function bytesToKilobytes(bytes: number): number {
  return bytes / 1024
}

export function preciseAdd(num1: number, num2: number): number {
  const num1Str = String(num1)
  const num2Str = String(num2)

  const num1Decimals = (num1Str.split('.')[1] || '').length
  const num2Decimals = (num2Str.split('.')[1] || '').length
  const maxDecimals = Math.max(num1Decimals, num2Decimals)

  const multiplier = 10 ** maxDecimals
  const int1 = Math.round(num1 * multiplier)
  const int2 = Math.round(num2 * multiplier)

  return (int1 + int2) / multiplier
}

export function preciseSubtract(num1: number, num2: number): number {
  const num1Str = String(num1)
  const num2Str = String(num2)

  const num1Decimals = (num1Str.split('.')[1] || '').length
  const num2Decimals = (num2Str.split('.')[1] || '').length
  const maxDecimals = Math.max(num1Decimals, num2Decimals)

  const multiplier = 10 ** maxDecimals
  const int1 = Math.round(num1 * multiplier)
  const int2 = Math.round(num2 * multiplier)

  return (int1 - int2) / multiplier
}
