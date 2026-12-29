import { kebabCase } from 'es-toolkit/string'

import accountSecurity from './en-US/account-security.json'
import adminApis from './en-US/admin-apis.json'
import appRunnerLogs from './en-US/app-runner-logs.json'
import apps from './en-US/apps.json'
import auditLog from './en-US/audit-log.json'
import authentication from './en-US/authentication.json'
import branding from './en-US/branding.json'
import common from './en-US/common.json'
import contacts from './en-US/contacts.json'
import credentials from './en-US/credentials.json'
import dashboard from './en-US/dashboard.json'
import environment from './en-US/environment.json'
import group from './en-US/group.json'
import license from './en-US/license.json'
import loginSettings from './en-US/login-settings.json'
import login from './en-US/login.json'
import member from './en-US/member.json'
import otel from './en-US/otel.json'
import passwordPolicy from './en-US/password-policy.json'
import pluginManage from './en-US/plugin-manage.json'
import rbac from './en-US/rbac.json'
import settings from './en-US/settings.json'
import workspace from './en-US/workspace.json'
import usageControl from './en-US/usage-control.json'

const resources = {
  accountSecurity,
  adminApis,
  appRunnerLogs,
  apps,
  auditLog,
  authentication,
  branding,
  common,
  contacts,
  credentials,
  dashboard,
  environment,
  group,
  license,
  loginSettings,
  login,
  member,
  otel,
  passwordPolicy,
  pluginManage,
  rbac,
  settings,
  workspace,
  usageControl,
}

export default resources

export const namespacesCamelCase = Object.keys(resources)
export const namespacesKebabCase = namespacesCamelCase.map(ns => kebabCase(ns))
