export const PluginCategoryEnum = {
  MODEL: 'model',
  TOOL: 'tool',
  AGENT_STRATEGY: 'agent-strategy',
  TRIGGER: 'trigger',
  DATA_SOURCE: 'datasource',
  EXTENSION: 'extension',
}

export { getPluginIconUrlFromMarketplace, useGetPluginFromMarketplace, useGetPluginVersionsFromMarketplace } from './marketplace'
export * from './queries'
export * from './mutations'
