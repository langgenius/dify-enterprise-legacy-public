export type ContactChannel = 'email' | 'feishu' | 'lark' | 'slack' | 'dingtalk' | 'ms_teams' | 'we_com'

export type ImProvider = Exclude<ContactChannel, 'email'>

export type ImIdentity = {
  id: string
  name: string
  email: string
  providerUserId?: string
  bound?: boolean
}

export type ImBinding = {
  id?: string
  provider: ImProvider
  identity?: ImIdentity
}

export type Contact = {
  id: string
  name: string
  email: string
  avatarUrl?: string
  avatarColor?: string
  bindings: ImBinding[]
  joinedAt: string
}
