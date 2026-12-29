export const MIN_CPU_MILLICORES = 100
export const CPU_BUTTON_STEP_MILLICORES = 100

const MAX_CPU_MILLICORES = 2_147_483_647
const cpuInputPattern = /^(\d+)(?:\.(\d{0,3}))?$/

export function parseCpuInput(value: string): number | undefined {
  const match = cpuInputPattern.exec(value.trim())
  if (!match)
    return undefined

  const whole = Number(match[1])
  const fraction = Number((match[2] ?? '').padEnd(3, '0'))
  if (!Number.isSafeInteger(whole) || !Number.isSafeInteger(fraction))
    return undefined

  const millicores = whole * 1000 + fraction
  if (!Number.isSafeInteger(millicores) || millicores < MIN_CPU_MILLICORES || millicores > MAX_CPU_MILLICORES)
    return undefined
  return millicores
}

export function requireCpuInput(value: string): number {
  const millicores = parseCpuInput(value)
  if (millicores === undefined)
    throw new Error('CPU input is invalid')
  return millicores
}

export function requireMillicores(value: number | undefined, field: string, minimum: number = 0): number {
  if (value === undefined || !Number.isInteger(value) || value < minimum || value > MAX_CPU_MILLICORES)
    throw new Error(`${field} is missing or invalid`)
  return value
}

export function formatMillicores(value: number): string {
  if (!Number.isInteger(value) || value < 0 || value > MAX_CPU_MILLICORES)
    throw new Error('CPU value is invalid')
  const whole = Math.floor(value / 1000)
  const fraction = value % 1000
  if (fraction === 0)
    return String(whole)
  return `${whole}.${String(fraction).padStart(3, '0')}`.replace(/0+$/, '')
}
