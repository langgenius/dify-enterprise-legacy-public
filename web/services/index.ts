import {
  type ClientTransport,
  createAdminSecretKeyClient,
  createDefaultTransport,
  createEnterpriseBrandingClient,
  createEnterpriseMFAClient,
  createEnterpriseMemberClient,
  createEnterprisePasswordPolicyClient,
  createEnterpriseSSOClient,
  createEnterpriseSystemClient,
  createEnterpriseUserClient,
  createEnterpriseWorkspaceClient,
  createLicenseClient,
  createOtelExporterServiceClient,
  createPluginClient,
  createResourceGroupServiceClient,
  createSCIMProvisioningClient,
  createWebAppAuthClient,
} from '../server/api/enterprise'
import {
  type ClientTransport as AppDeployClientTransport,
  createDefaultTransport as createAppDeployDefaultTransport,
  createDashboardAppRunnerLogServiceClient,
  createDashboardAppServiceClient,
  createDashboardDeploymentOperationServiceClient,
  createDashboardEnvironmentServiceClient,
} from '../server/api/appdeploy/v1'
import { request } from './base'
import { createFeaturesClient, createInstalledPluginClient, createPluginInstallTaskClient, createPluginInstanceClient, createPluginManagerCredentialClient, createPluginManagerCredentialPolicyClient, createPluginManagerCredentialTenantJoinClient, createPluginManagerMetricsClient, createPluginManagerPluginClient } from '../server/api/plugin_manager'

const enterpriseSelfReportingReads = new Set(['EnterpriseMember/ListMemberWorkspaces'])

const lazyFetch: typeof globalThis.fetch = (...args) => globalThis.fetch(...args)

const enterpriseTransport: ClientTransport = {
  ...createDefaultTransport({ request: lazyFetch }),
  unary: (path, method, body, meta) => {
    const req = {
      path,
      method,
      body,
    }
    if (enterpriseSelfReportingReads.has(`${meta.service}/${meta.method}`))
      return request(req, meta, { silentError: true })
    return request(req, meta)
  },
}

const selfReportingReads = new Set(['DashboardAppService/GetApp', 'DashboardAppService/GetAppActivity'])

const appDeployTransport: AppDeployClientTransport = {
  ...createAppDeployDefaultTransport({ request: lazyFetch }),
  unary: (path, method, body, meta) => request({
    path,
    method,
    body,
  }, meta, { silentError: selfReportingReads.has(`${meta.service}/${meta.method}`) }),
}

export const enterpriseUserClient = createEnterpriseUserClient(enterpriseTransport)
export const enterpriseWorkspaceClient = createEnterpriseWorkspaceClient(enterpriseTransport)
export const enterpriseMemberClient = createEnterpriseMemberClient(enterpriseTransport)
export const enterpriseSSOClient = createEnterpriseSSOClient(enterpriseTransport)
export const adminSecretKeyClient = createAdminSecretKeyClient(enterpriseTransport)
export const licenseClient = createLicenseClient(enterpriseTransport)
export const scimClient = createSCIMProvisioningClient(enterpriseTransport)
export const brandingClient = createEnterpriseBrandingClient(enterpriseTransport)
export const mfaClient = createEnterpriseMFAClient(enterpriseTransport)
export const webAppAuthClient = createWebAppAuthClient(enterpriseTransport)
export const dashboardAppClient = createDashboardAppServiceClient(appDeployTransport)
export const dashboardAppRunnerLogClient = createDashboardAppRunnerLogServiceClient(appDeployTransport)
export const dashboardDeploymentOperationClient = createDashboardDeploymentOperationServiceClient(appDeployTransport)
export const dashboardEnvironmentClient = createDashboardEnvironmentServiceClient(appDeployTransport)
export const pluginClient = createPluginClient(enterpriseTransport)
export const pluginManagerCredentialClient = createPluginManagerCredentialClient(enterpriseTransport)
export const pluginManagerCredentialTenantJoinClient = createPluginManagerCredentialTenantJoinClient(enterpriseTransport)
export const enterpriseSystemClient = createEnterpriseSystemClient(enterpriseTransport)
export const installedPluginClient = createInstalledPluginClient(enterpriseTransport)
export const pluginManagerCredentialPolicyClient = createPluginManagerCredentialPolicyClient(enterpriseTransport)
export const pluginManagerClient = createPluginManagerPluginClient(enterpriseTransport)
export const pluginInstallTaskClient = createPluginInstallTaskClient(enterpriseTransport)
export const pluginInstanceClient = createPluginInstanceClient(enterpriseTransport)
export const enterprisePasswordPolicyClient = createEnterprisePasswordPolicyClient(enterpriseTransport)
export const otelExporterServiceClient = createOtelExporterServiceClient(enterpriseTransport)
export const pluginManagerMetricsClient = createPluginManagerMetricsClient(enterpriseTransport)
export const featuresClient = createFeaturesClient(enterpriseTransport)
export const resourceGroupClient = createResourceGroupServiceClient(enterpriseTransport)
