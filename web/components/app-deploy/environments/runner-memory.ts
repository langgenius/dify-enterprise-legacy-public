import type { TFunction } from 'i18next'

// Mirrors ResolveRunnerMemory in server/pkg/appdeploy/biz/resources.go. The
// server stays the authority — it validates every write and returns min_mib on
// every read — but a form lets an operator move CPU and memory together, and
// the floor has to follow the slider rather than the last response.

const millicoresPerWorker = 125
const minWorkerPoolSize = 4
const baseRequestMib = 384
const perWorkerRequestMib = 16
const baseLimitMib = 512
const perWorkerLimitMib = 32

function workerPoolSize(cpuMillicores: number): number {
  const workers = Math.floor(cpuMillicores / millicoresPerWorker)
  const rounded = cpuMillicores % millicoresPerWorker >= 63 ? workers + 1 : workers
  return Math.max(minWorkerPoolSize, rounded)
}

export function minMemoryMib(cpuMillicores: number): number {
  return baseRequestMib + workerPoolSize(cpuMillicores) * perWorkerRequestMib
}

export function defaultMaxMemoryMib(cpuMillicores: number): number {
  return baseLimitMib + workerPoolSize(cpuMillicores) * perWorkerLimitMib
}

// An empty field carries no ceiling, which is always valid.
export function parseMaxMemoryMib(value: string): number | undefined {
  return value.trim() === '' ? undefined : Number(value)
}

// UpdateEnvironment is a patch: an absent ceiling leaves the stored one alone.
// Clearing has to be said, and zero says it -- a ceiling below the floor its
// CPU implies is never a value an operator can mean.
export function maxMemoryMibPatch(value: string): number {
  return parseMaxMemoryMib(value) ?? 0
}

export function belowMemoryFloor(value: string, cpuMillicores: number | undefined): boolean {
  if (cpuMillicores === undefined)
    return false
  const chosen = parseMaxMemoryMib(value)
  return chosen !== undefined && (!Number.isFinite(chosen) || chosen < minMemoryMib(cpuMillicores))
}

type IssueCollector = {
  addIssue: (issue: {
    code: 'custom',
    path: string[],
    message: string
  }) => void
}

// The floor moves with CPU, so the message has to be built from the values
// being checked rather than fixed when the schema is.
export function checkMemoryFloor(ctx: IssueCollector, value: string, cpuMillicores: number, t: TFunction) {
  if (!belowMemoryFloor(value, cpuMillicores))
    return
  ctx.addIssue({
    code: 'custom',
    path: ['maxMemoryMib'],
    message: t('validation.memoryMin', { min: minMemoryMib(cpuMillicores) }),
  })
}
