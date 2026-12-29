import { fireEvent, render, screen } from '@testing-library/react'
import { useEnvironmentCPUQuota } from '@/services/license'
import EnvironmentsPage from '../page'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => ({
      'actions.create': 'Create environment',
      'quota.available': 'Available',
      'quota.exhaustedDescription': 'All licensed vCPU has been allocated.',
    })[key] ?? key,
  }),
}))

jest.mock('@/services/license', () => ({
  useEnvironmentCPUQuota: jest.fn(),
}))

jest.mock('@/components/breadcrumb', () => ({
  __esModule: true,
  default: () => null,
}))

jest.mock('@/components/ui/heading', () => ({
  Heading: () => null,
}))

jest.mock('@/components/app-deploy/environments/environment-table', () => ({
  EnvironmentTable: () => null,
}))

jest.mock('@/components/app-deploy/environments/create-environment-dialog', () => ({
  CreateEnvironmentDialog: ({ open }: { open: boolean }) => open ? <div>Environment dialog open</div> : null,
}))

const mockUseEnvironmentCPUQuota = jest.mocked(useEnvironmentCPUQuota)

function renderPage(usedMillicores: number) {
  mockUseEnvironmentCPUQuota.mockReturnValue({
    usedMillicores,
    limitMillicores: 10_000,
  })
  render(<EnvironmentsPage />)
  return screen.getByRole('button', { name: 'Create environment' })
}

describe('EnvironmentsPage create action', () => {
  it('opens the create dialog while licensed CPU remains', () => {
    const button = renderPage(9_000)

    expect(button).toBeEnabled()
    fireEvent.click(button)

    expect(screen.getByText('Environment dialog open')).toBeInTheDocument()
  })

  it.each([10_000, 11_000])('disables creation when %i millicores are allocated', async (usedMillicores) => {
    const button = renderPage(usedMillicores)

    expect(button).toBeDisabled()
    fireEvent.focus(button.parentElement as HTMLElement)

    expect(await screen.findByRole('tooltip')).toHaveTextContent('All licensed vCPU has been allocated.')
  })
})
