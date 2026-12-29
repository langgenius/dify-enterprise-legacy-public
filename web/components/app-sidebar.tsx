'use client'

// React/Next.js imports
import Link from 'next/link'
import { usePathname } from 'next/navigation'
import { useTranslation } from 'react-i18next'

// UI components
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
} from '@/components/ui/sidebar'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from './ui/collapsible'

// Icons
import { MobileIcon } from '@radix-ui/react-icons'
import type { LucideIcon } from 'lucide-react'
import {
  Activity,
  AppWindowIcon,
  AppWindowMac,
  Boxes,
  ChevronDown,
  Command,
  Fingerprint,
  FolderCog,
  GemIcon,
  History,
  Keyboard,
  Layers,
  LayoutDashboard,
  LogsIcon,
  MessagesSquare,
  ServerIcon,
  Settings,
  ShieldAlertIcon,
  ShieldCheck,
  ShieldIcon,
  ShieldPlusIcon,
  Ticket,
  Tickets,
  Unplug,
  User,
  UserCog2,
  Users2,
} from 'lucide-react'

// Utils/hooks
import type { NavItem } from '@/types/navigation'
import { getReleaseVersion, getResourceGroupEnabled } from '@/config'
import { isEnvironmentManagementEnabled, useEnvironmentCapabilities } from '@/services/environments'
import { useLicenseStatus } from '@/services/license'
import { LicenseStatusEnum } from '@/types/license'

type SidebarNavItem = NavItem & {
  childUrls?: string[]
}

export function AppSidebar() {
  const pathname = usePathname()
  const { t } = useTranslation()
  const version = getReleaseVersion()
  const { data: licenseStatus } = useLicenseStatus()
  const { data: environmentCapabilities } = useEnvironmentCapabilities(true)
  const environmentManagementEnabled = isEnvironmentManagementEnabled(environmentCapabilities?.backend)
  const isOverLimit = licenseStatus?.status === LicenseStatusEnum.OVER_LIMIT
  // Menu items.
  const items: SidebarNavItem[] = [
    {
      title: t('menus.Workspaces', { ns: 'dashboard' }),
      url: '/dashboard/workspaces',
      icon: LayoutDashboard,
      label: 'workspaces',
    },
    {
      title: t('menus.Apps', { ns: 'dashboard' }),
      url: '/dashboard/apps',
      icon: AppWindowMac,
      label: 'apps',
    },
    {
      title: t('menus.Members', { ns: 'dashboard' }),
      url: '/dashboard/members',
      icon: User,
      label: 'members',
    },
    {
      title: t('menus.RBAC.Title', { ns: 'dashboard' }),
      icon: ShieldCheck,
      label: 'rbac',
      children: [
        {
          title: t('menus.RBAC.WorkspacePermission', {
            ns: 'dashboard',
          }),
          icon: FolderCog,
          label: 'workspace-permission',
          url: '/dashboard/rbac/workspace-permission',
        },
        {
          title: t('menus.RBAC.AccessPolicy', {
            ns: 'dashboard',
          }),
          icon: ShieldIcon,
          label: 'access-policy',
          url: '/dashboard/rbac/access-policy',
        },
      ],
    },
    ...(environmentManagementEnabled ? [{
      title: t('menus.Environments', { ns: 'dashboard' }),
      url: '/dashboard/environments',
      icon: Boxes,
      label: 'environments',
    }] : []),
    {
      title: t('menus.PluginManage', { ns: 'dashboard' }),
      url: '/dashboard/plugin-manage',
      icon: Unplug,
      label: 'plugin-manage',
    },
    {
      title: t('menus.Credentials', { ns: 'dashboard' }),
      url: '/dashboard/credentials',
      icon: Tickets,
      label: 'credentials',
      childUrls: ['tools', 'models'],
    },
    ...(getResourceGroupEnabled() ? [{
      title: t('menus.UsageControl', { ns: 'dashboard' }),
      url: '/dashboard/usage-control',
      icon: Layers,
      label: 'usage-control',
    }] : []),
    {
      title: t('menus.AppRunnerLogs', { ns: 'dashboard' }),
      url: '/dashboard/invocation-logs',
      icon: History,
      label: 'invocation-logs',
    },
    {
      title: t('menus.AuditLog', { ns: 'dashboard' }),
      url: '/dashboard/audit-log',
      icon: LogsIcon,
      label: 'audit-log',
    },
    {
      title: t('menus.Authentication', { ns: 'dashboard' }),
      icon: Fingerprint,
      label: 'authentication',
      children: [{
        title: t('menus.SSO.Workspace', { ns: 'dashboard' }),
        icon: FolderCog,
        label: 'workspace-sso',
        url: '/dashboard/authentication/workspace',
      },
      {
        title: t('menus.SSO.WebApp', { ns: 'dashboard' }),
        icon: AppWindowIcon,
        label: 'webapp-sso',
        url: '/dashboard/authentication/webapp',
      }],
    },
    {
      title: t('platform.title', { ns: 'contacts' }),
      url: '/dashboard/im-platforms',
      icon: MessagesSquare,
      label: 'im-platforms',
    },
    {
      title: t('menus.Branding', { ns: 'dashboard' }),
      url: '/dashboard/branding',
      icon: GemIcon,
      label: 'branding',
    },
    {
      title: t('menus.AdminApis', { ns: 'dashboard' }),
      url: '/dashboard/admin-apis',
      icon: ServerIcon,
      label: 'admin-apis',
    },
    {
      title: t('menus.Settings', { ns: 'dashboard' }),
      icon: Settings,
      label: 'settings',
      children: [
        {
          title: t('menus.Otel', { ns: 'dashboard' }),
          url: '/dashboard/otel',
          icon: Activity,
          label: 'otel',
        },
        {
          title: t('menus.SystemUsers', { ns: 'dashboard' }),
          url: '/dashboard/settings',
          icon: Users2,
          label: 'users',
        },
        {
          title: t('menus.SSO.TwoStep', { ns: 'dashboard' }),
          icon: ShieldIcon,
          label: 'two-step',
          url: '/dashboard/authentication/two-step',
        },
        {
          title: t('menus.LoginSettings', { ns: 'dashboard' }),
          icon: UserCog2,
          label: 'login-settings',
          url: '/dashboard/login-settings',
        },
        {
          title: t('menus.PasswordPolicy', { ns: 'dashboard' }),
          icon: ShieldPlusIcon,
          label: 'password-policy',
          url: '/dashboard/password-policy',
        },
        {
          title: t('menus.License', { ns: 'dashboard' }),
          url: '/dashboard/license',
          icon: Ticket,
          label: 'license',
        },
      ],
    },
    {
      title: t('menus.AccountSecurity', { ns: 'dashboard' }),
      icon: ShieldAlertIcon,
      label: 'account-security',
      children: [{
        title: t('menus.TwoStepVerification', { ns: 'dashboard' }),
        url: '/dashboard/account-security/two-step',
        label: 'two-step',
        icon: MobileIcon as LucideIcon,
      },
      {
        title: t('menus.Password', { ns: 'dashboard' }),
        url: '/dashboard/account-security/password',
        label: 'password',
        icon: Keyboard,
      },
      ],
    },
  ]

  // In over-limit mode the console is restricted to member management, workspace
  // management, and the license page (to review status / re-activate).
  const overLimitItems: SidebarNavItem[] = [
    {
      title: t('menus.Workspaces', { ns: 'dashboard' }),
      url: '/dashboard/workspaces',
      icon: LayoutDashboard,
      label: 'workspaces',
    },
    {
      title: t('menus.Members', { ns: 'dashboard' }),
      url: '/dashboard/members',
      icon: User,
      label: 'members',
    },
    {
      title: t('menus.License', { ns: 'dashboard' }),
      url: '/dashboard/license',
      icon: Ticket,
      label: 'license',
    },
  ]
  const visibleItems = isOverLimit ? overLimitItems : items

  return (
    <Sidebar className='z-45 bg-white'>
      <SidebarHeader>
        <div className='p-1'>
          <Command size={24} />
        </div>
      </SidebarHeader>
      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupContent>
            <SidebarMenu>
              {visibleItems.map((item) => {
                if ((item.children?.length ?? 0) > 0)
                  return renderMenuItemGroup(item, pathname)
                else
                  return renderMenuItem(item, pathname)
              })}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>
      {version ? <SidebarFooter>
        <span className='text-xs text-muted-foreground'>v{version}</span>
      </SidebarFooter> : null}
    </Sidebar>
  )
}

function renderMenuItem(item: SidebarNavItem, activePath: string) {
  let isActive = isPathActive(item.url, activePath)
  if (item.childUrls)
    isActive = item.childUrls.some(url => isPathActive(`${item.url}/${url}`, activePath))

  let defaultLinkUrl = item.url
  if (item.childUrls && item.childUrls.length > 0)
    defaultLinkUrl = `${item.url}/${item.childUrls[0]}`

  return (
    <SidebarMenuItem key={item.label}>
      <SidebarMenuButton asChild isActive={isActive}>
        <Link href={defaultLinkUrl!}>
          {item.icon && <item.icon />}
          <span>{item.title}</span>
        </Link>
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}

function renderMenuItemGroup(menuItem: SidebarNavItem, activePath: string) {
  return (
    <Collapsible key={menuItem.label} defaultOpen className="group/collapsible">
      <SidebarMenuItem>
        <CollapsibleTrigger asChild>
          <SidebarMenuButton>
            {menuItem.icon && <menuItem.icon />}
            <span>{menuItem.title}</span>
            <ChevronDown className="ml-auto transition-transform group-data-[state=open]/collapsible:rotate-180" />
          </SidebarMenuButton>
        </CollapsibleTrigger>
        <CollapsibleContent>
          <SidebarMenuSub>
            {menuItem.children!.map((item) => {
              return (
                <SidebarMenuSubItem key={item.label}>
                  <SidebarMenuSubButton asChild isActive={isPathActive(item.url, activePath)}>
                    <Link href={item.url!}>
                      {item.icon && <item.icon />}
                      <span>{item.title}</span>
                    </Link>
                  </SidebarMenuSubButton>
                </SidebarMenuSubItem>
              )
            })}
          </SidebarMenuSub>
        </CollapsibleContent>
      </SidebarMenuItem>
    </Collapsible>
  )
}

function isPathActive(itemPath: string | undefined, activePath: string) {
  if (!itemPath)
    return false

  return itemPath === activePath || activePath.startsWith(`${itemPath}/`)
}
