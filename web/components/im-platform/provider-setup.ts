import { getDocLanguage } from '@/i18n/languages'
import type { ImProvider } from '@/components/contacts/types'

const guidePaths: Record<ImProvider, string> = {
  slack: 'slack',
  feishu: 'feishu-lark',
  lark: 'feishu-lark',
  dingtalk: 'dingtalk',
  ms_teams: 'ms-teams',
  we_com: 'wecom',
}

export function getPlatformGuideUrl(language: string, provider?: ImProvider) {
  return `https://enterprise-docs.dify.ai/${getDocLanguage(language)}/use/workspace/channels/${provider ? guidePaths[provider] : 'overview'}`
}

export const callbackSetups: Partial<Record<ImProvider, {
  consoleUrl: string,
  path: 'feishu' | 'slack' | 'ms_teams'
}>> = {
  feishu: {
    consoleUrl: 'https://open.feishu.cn/app',
    path: 'feishu',
  },
  lark: {
    consoleUrl: 'https://open.larksuite.com/app',
    path: 'feishu',
  },
  slack: {
    consoleUrl: 'https://api.slack.com/apps',
    path: 'slack',
  },
  ms_teams: {
    consoleUrl: 'https://portal.azure.com/#browse/Microsoft.BotService%2FbotServices',
    path: 'ms_teams',
  },
}
