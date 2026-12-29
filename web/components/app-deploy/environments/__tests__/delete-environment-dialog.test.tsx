import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useRouter } from 'next/navigation'
import { useDeleteEnvironment, useEnvironmentBlockingApps } from '@/services/environments'
import type { Environment } from '@/services/environments'
import { DeleteEnvironmentDialog } from '../delete-environment-dialog'

jest.mock('next/navigation', () => ({
  useRouter: jest.fn(),
}))

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, options?: { count?: number }) => options?.count === undefined ? key : `${key}:${options.count}`,
  }),
}))

jest.mock('@/services/environments', () => ({
  useDeleteEnvironment: jest.fn(),
  useEnvironmentBlockingApps: jest.fn(),
}))

const mockUseRouter = jest.mocked(useRouter)
const mockUseDeleteEnvironment = jest.mocked(useDeleteEnvironment)
const mockUseEnvironmentBlockingApps = jest.mocked(useEnvironmentBlockingApps)
const environment = {
  id: 'environment-1',
  displayName: 'Production',
  cpuPoolMillicores: 1000,
} as Environment

function blockingResult(undeployRequiredCount: number, stoppingCount: number) {
  return {
    data: {
      undeployRequiredCount,
      stoppingCount,
      names: ['Payments'],
      hasTransitionalApps: stoppingCount > 0,
    },
    isPending: false,
    isError: false,
  } as ReturnType<typeof useEnvironmentBlockingApps>
}

describe('DeleteEnvironmentDialog', () => {
  const mutateAsync = jest.fn()

  beforeEach(() => {
    mutateAsync.mockReset()
    mutateAsync.mockResolvedValue(undefined)
    mockUseRouter.mockReturnValue({ push: jest.fn() } as never)
    mockUseDeleteEnvironment.mockReturnValue({
      mutateAsync,
      isPending: false,
    } as never)
  })

  it('distinguishes apps requiring undeploy from apps still stopping', () => {
    mockUseEnvironmentBlockingApps.mockReturnValue(blockingResult(1, 1))
    const { rerender } = render(
      <DeleteEnvironmentDialog environment={environment} open onOpenChange={jest.fn()} />,
    )
    expect(screen.getByText('delete.blocked:1')).toBeInTheDocument()

    mockUseEnvironmentBlockingApps.mockReturnValue(blockingResult(0, 2))
    rerender(<DeleteEnvironmentDialog environment={environment} open onOpenChange={jest.fn()} />)
    expect(screen.getByText('delete.stopping:2')).toBeInTheDocument()
  })

  it('allows deletion after the stopping blockers disappear', async () => {
    const onOpenChange = jest.fn()
    mockUseEnvironmentBlockingApps.mockReturnValue(blockingResult(0, 0))
    render(<DeleteEnvironmentDialog environment={environment} open onOpenChange={onOpenChange} />)

    fireEvent.click(screen.getByRole('button', { name: 'delete.confirm' }))

    await waitFor(() => expect(mutateAsync).toHaveBeenCalledWith('environment-1'))
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })
})
