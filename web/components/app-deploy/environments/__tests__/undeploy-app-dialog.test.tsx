import { render, screen } from '@testing-library/react'
import { useUndeployEnvironmentApp } from '@/services/environments'
import type { EnvironmentDeployedApp } from '@/services/environments'
import { UndeployAppDialog } from '../undeploy-app-dialog'

jest.mock('react-i18next', () => ({
  Trans: ({ i18nKey, values }: {
    i18nKey: string
    values: { environment: string }
  }) => `${i18nKey}:${values.environment}`,
  useTranslation: () => ({
    t: (key: string, options?: {
      environment?: string
      name?: string
    }) => {
      if (options?.environment)
        return `${key}:${options.environment}`
      if (options?.name)
        return `${key}:${options.name}`
      return key
    },
  }),
}))

jest.mock('@/services/environments', () => ({
  useUndeployEnvironmentApp: jest.fn(),
}))

const mockUseUndeployEnvironmentApp = jest.mocked(useUndeployEnvironmentApp)
const app = {
  deploymentId: 'deployment-1',
  app: {
    displayName: 'Customer support',
  },
} as EnvironmentDeployedApp

describe('UndeployAppDialog', () => {
  it('explains the scope and consequences of undeployment', () => {
    mockUseUndeployEnvironmentApp.mockReturnValue({
      isPending: false,
      mutateAsync: jest.fn(),
    } as never)

    render(
      <UndeployAppDialog
        environmentId="environment-1"
        environmentName="staging"
        app={app}
        open
        onOpenChange={jest.fn()}
      />,
    )

    expect(screen.getByText('undeploy.title:Customer support')).toBeInTheDocument()
    expect(screen.getByText('undeploy.description:staging')).toBeInTheDocument()
    expect(screen.getByText('undeploy.impact')).toBeInTheDocument()
    expect(screen.getByText('undeploy.redeploy')).toBeInTheDocument()
  })
})
