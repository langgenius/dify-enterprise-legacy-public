import { fireEvent, render, screen } from '@testing-library/react'
import type { DashboardAppEnvironment } from '@/services/apps'
import { EnvironmentSummaryCell } from '../environment-summary'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}))

const builtIn: DashboardAppEnvironment = {
  builtIn: true,
  status: 'APP_DEPLOYMENT_STATUS_RUNNING',
}

function deployed(name: string, status: DashboardAppEnvironment['status']): DashboardAppEnvironment {
  return {
    builtIn: false,
    environment: {
      id: `${name}-id`,
      displayName: name,
    },
    status,
  }
}

describe('EnvironmentSummaryCell', () => {
  it('renders not deployed without a tooltip', () => {
    render(<EnvironmentSummaryCell environments={[]} environmentsEnabled />)

    expect(screen.getByText('environments.notDeployed')).not.toHaveAttribute('tabindex')
  })

  it('names built-in instead of counting it when it runs alone', () => {
    const { container } = render(<EnvironmentSummaryCell environments={[builtIn]} environmentsEnabled />)

    expect(container).toHaveTextContent('environments.builtIn · status.APP_DEPLOYMENT_STATUS_RUNNING')
    expect(container).not.toHaveTextContent('1')
  })

  it('counts each status on its own, built-in included', () => {
    const { container } = render(<EnvironmentSummaryCell
      environments={[deployed('prod', 'APP_DEPLOYMENT_STATUS_FAILED'), builtIn, deployed('staging', 'APP_DEPLOYMENT_STATUS_RUNNING')]}
      environmentsEnabled
    />)

    expect(container.querySelector('[tabindex]')).toHaveTextContent(
      '2status.APP_DEPLOYMENT_STATUS_RUNNING1status.APP_DEPLOYMENT_STATUS_FAILED')
  })

  it('keeps an app whose every deploy failed apart from one never deployed', () => {
    const { container } = render(<EnvironmentSummaryCell
      environments={[deployed('prod', 'APP_DEPLOYMENT_STATUS_FAILED')]}
      environmentsEnabled
    />)

    expect(container.querySelector('[tabindex]')).toHaveTextContent('1status.APP_DEPLOYMENT_STATUS_FAILED')
    expect(screen.queryByText('environments.notDeployed')).not.toBeInTheDocument()
  })

  it('never shows a status it cannot place as running', () => {
    const { container } = render(<EnvironmentSummaryCell
      environments={[deployed('prod', undefined), deployed('qa', 'APP_DEPLOYMENT_STATUS_UNSPECIFIED')]}
      environmentsEnabled
    />)

    expect(container.querySelector('[tabindex]')).toHaveTextContent('2status.APP_DEPLOYMENT_STATUS_ABNORMAL')
    expect(container).not.toHaveTextContent('status.APP_DEPLOYMENT_STATUS_RUNNING')
  })

  it('lists every environment with its status on focus', async () => {
    const environments = [
      builtIn,
      ...Array.from({ length: 30 }, (_, index) => deployed(`env-${index}`, 'APP_DEPLOYMENT_STATUS_RUNNING')),
      deployed('prod', 'APP_DEPLOYMENT_STATUS_FAILED'),
    ]
    render(<EnvironmentSummaryCell environments={environments} environmentsEnabled />)

    fireEvent.focus(screen.getByText('31').closest('[tabindex]') as HTMLElement)

    const tooltip = await screen.findByRole('tooltip')
    expect(tooltip).toHaveTextContent('environments.builtIn')
    expect(tooltip).toHaveTextContent('env-29')
    expect(tooltip).toHaveTextContent('prod')
    expect(tooltip.querySelectorAll('li')).toHaveLength(32)
    expect(document.querySelector('[data-slot="tooltip-content"] ul')).toHaveClass('overflow-y-auto')
  })

  it('reads as a plain deployment status where environments are not in use', () => {
    const { rerender } = render(<EnvironmentSummaryCell environments={[builtIn]} environmentsEnabled={false} />)
    expect(screen.getByText('status.APP_DEPLOYMENT_STATUS_RUNNING')).toBeInTheDocument()
    expect(screen.queryByText(/environments\./)).not.toBeInTheDocument()
    expect(document.querySelector('[tabindex]')).toBeNull()

    rerender(<EnvironmentSummaryCell environments={[]} environmentsEnabled={false} />)
    expect(screen.getByText('environments.notDeployed')).toBeInTheDocument()
  })
})
