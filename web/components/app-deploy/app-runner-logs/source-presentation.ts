import type { AppRunnerLogSource } from '@/server/api/appdeploy/v1'

export const appRunnerLogSources = [
  'APP_RUNNER_LOG_SOURCE_WEB_APP',
  'APP_RUNNER_LOG_SOURCE_SERVICE_API',
  'APP_RUNNER_LOG_SOURCE_TRIGGER',
  'APP_RUNNER_LOG_SOURCE_EXPLORE',
  'APP_RUNNER_LOG_SOURCE_DEBUGGER',
  'APP_RUNNER_LOG_SOURCE_VALIDATION',
  'APP_RUNNER_LOG_SOURCE_OPENAPI',
] as const satisfies readonly AppRunnerLogSource[]

export const appRunnerLogSourceLabelKeys: Record<AppRunnerLogSource, string> = {
  APP_RUNNER_LOG_SOURCE_UNSPECIFIED: 'source.unspecified',
  APP_RUNNER_LOG_SOURCE_WEB_APP: 'source.webApp',
  APP_RUNNER_LOG_SOURCE_SERVICE_API: 'source.serviceApi',
  APP_RUNNER_LOG_SOURCE_TRIGGER: 'source.trigger',
  APP_RUNNER_LOG_SOURCE_EXPLORE: 'source.explore',
  APP_RUNNER_LOG_SOURCE_DEBUGGER: 'source.debugger',
  APP_RUNNER_LOG_SOURCE_VALIDATION: 'source.validation',
  APP_RUNNER_LOG_SOURCE_OPENAPI: 'source.openapi',
}
