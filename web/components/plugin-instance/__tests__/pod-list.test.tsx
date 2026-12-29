import { fireEvent, render, screen } from '@testing-library/react'
import { PodList } from '../pod-list'

const mockScalePluginInstance = jest.fn().mockResolvedValue(undefined)
const mockReplicas: Record<string, number> = {
  first: 2,
  second: 5,
}

jest.mock('../../../services/plugin-manage', () => ({
  useListPluginInstancePods: (pluginInstanceId: string) => ({
    data: {
      replicas: mockReplicas[pluginInstanceId],
      runners: [],
    },
    isLoading: false,
  }),
  useScalePluginInstance: (pluginInstanceId: string) => ({
    mutateAsync: (params: { replicas: number }) => mockScalePluginInstance(pluginInstanceId, params),
    isPending: false,
  }),
  useRestartPluginInstance: () => ({
    mutateAsync: jest.fn().mockResolvedValue(undefined),
    isPending: false,
  }),
}))

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

jest.mock('../number-picker', () => ({
  NumberPicker: ({ value, onChange }: {
    value: number,
    onChange: (value: number) => void
  }) => (
    <button type="button" aria-label="replica-picker" onClick={() => onChange(value + 1)}>{value}</button>
  ),
}))

jest.mock('../../base/pop-confirm', () => ({
  PopConfirm: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  PopConfirmClose: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  PopConfirmContent: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  PopConfirmDescription: ({ children }: { children: React.ReactNode }) => <span>{children}</span>,
  PopConfirmFooter: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  PopConfirmHeader: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  PopConfirmTitle: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  PopConfirmTrigger: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}))

describe('PodList', () => {
  beforeEach(() => {
    mockScalePluginInstance.mockClear()
  })

  it('resets the replica draft when the plugin instance changes', () => {
    const { rerender } = render(<PodList pluginInstanceId="first" pluginName="First plugin" />)

    expect(screen.getByRole('button', { name: 'replica-picker' })).toHaveTextContent('2')
    fireEvent.click(screen.getByRole('button', { name: 'replica-picker' }))
    expect(screen.getByText('pluginInstance.scaleDescription')).toBeInTheDocument()

    rerender(<PodList pluginInstanceId="second" pluginName="Second plugin" />)

    expect(screen.getByRole('button', { name: 'replica-picker' })).toHaveTextContent('5')
    expect(screen.queryByText('pluginInstance.scaleDescription')).not.toBeInTheDocument()
    expect(mockScalePluginInstance).not.toHaveBeenCalled()
  })
})
