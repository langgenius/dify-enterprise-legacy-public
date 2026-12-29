import { render, screen, waitFor } from '@testing-library/react'
import { useRouter } from 'next/navigation'
import { useEnvironmentCapabilities } from '@/services/environments'
import EnvironmentsLayout from '../layout'

jest.mock('next/navigation', () => ({
  useRouter: jest.fn(),
}))

jest.mock('@/services/environments', () => ({
  isEnvironmentManagementEnabled: (backend: string | undefined) => backend === 'ENVIRONMENT_BACKEND_KUBERNETES',
  useEnvironmentCapabilities: jest.fn(),
}))

jest.mock('@/components/loading', () => ({
  __esModule: true,
  default: () => <div>Loading</div>,
}))

const mockUseRouter = jest.mocked(useRouter)
const mockUseEnvironmentCapabilities = jest.mocked(useEnvironmentCapabilities)
const replace = jest.fn()

beforeEach(() => {
  replace.mockReset()
  mockUseRouter.mockReturnValue({ replace } as never)
})

describe('EnvironmentsLayout', () => {
  it('renders environment pages on Kubernetes', () => {
    mockUseEnvironmentCapabilities.mockReturnValue({
      data: { backend: 'ENVIRONMENT_BACKEND_KUBERNETES' },
      isSuccess: true,
      isError: false,
    } as never)

    render(<EnvironmentsLayout><div>Environment page</div></EnvironmentsLayout>)

    expect(screen.getByText('Environment page')).toBeInTheDocument()
    expect(replace).not.toHaveBeenCalled()
  })

  it('redirects External deployments away from environment pages', async () => {
    mockUseEnvironmentCapabilities.mockReturnValue({
      data: { backend: 'ENVIRONMENT_BACKEND_EXTERNAL' },
      isSuccess: true,
      isError: false,
    } as never)

    render(<EnvironmentsLayout><div>Environment page</div></EnvironmentsLayout>)

    expect(screen.queryByText('Environment page')).not.toBeInTheDocument()
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/dashboard'))
  })
})
