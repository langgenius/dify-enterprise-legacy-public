import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { ResourceConfigForm } from '../resource-config-form'

const mockUpdateResourceConfig = jest.fn().mockResolvedValue(undefined)
const mockAbortResourceConfigChanges = jest.fn().mockResolvedValue(undefined)
let mockConfig = {
  dirty: true,
  resourceConfig: {
    cpuLimit: 2,
    memoryLimit: 3 * 1024 * 1024 * 1024,
  },
}

jest.mock('../../../services/plugin-manage', () => ({
  useGetPluginResourceRequests: () => ({
    data: {
      cpuRequest: 1,
      memoryRequest: 2 * 1024 * 1024 * 1024,
    },
    isLoading: false,
  }),
  useGetPluginInstanceConfig: () => ({
    data: mockConfig,
    isLoading: false,
  }),
  useUpdateResourceConfig: () => ({
    mutateAsync: mockUpdateResourceConfig,
    isPending: false,
  }),
  useAbortResourceConfigChanges: () => ({
    mutateAsync: mockAbortResourceConfigChanges,
    isPending: false,
  }),
}))

jest.mock('ahooks', () => ({
  useDebounceFn: (fn: (...args: unknown[]) => unknown) => ({ run: fn }),
}))

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

jest.mock('../../base/input-number', () => ({
  InputNumber: ({ id, value, onChange }: {
    id: string,
    value: number,
    onChange: (value: number) => void
  }) => (
    <input aria-label={id} value={value} onChange={event => onChange(Number(event.target.value))} />
  ),
}))

jest.mock('../config-confirm-modal', () => ({
  ConfigConfirmModal: ({ onCompleted }: { onCompleted?: () => void }) => (
    <button type="button" onClick={() => onCompleted?.()}>apply</button>
  ),
}))

describe('ResourceConfigForm', () => {
  beforeEach(() => {
    mockConfig = {
      dirty: true,
      resourceConfig: {
        cpuLimit: 2,
        memoryLimit: 3 * 1024 * 1024 * 1024,
      },
    }
    mockUpdateResourceConfig.mockClear()
    mockAbortResourceConfigChanges.mockClear()
  })

  it('preserves edited values across query updates and resets for another instance', () => {
    const { rerender } = render(<ResourceConfigForm instanceId="first" />)
    const cpuInput = screen.getByLabelText('cpu-limit')

    expect(cpuInput).toHaveValue('2')
    expect(screen.getByLabelText('memory-limit')).toHaveValue('3')

    fireEvent.change(cpuInput, { target: { value: '4' } })

    mockConfig = {
      dirty: true,
      resourceConfig: {
        cpuLimit: 5,
        memoryLimit: 4 * 1024 * 1024 * 1024,
      },
    }
    rerender(<ResourceConfigForm instanceId="first" />)

    expect(screen.getByLabelText('cpu-limit')).toHaveValue('4')
    expect(screen.getByLabelText('memory-limit')).toHaveValue('4')

    rerender(<ResourceConfigForm instanceId="second" />)

    expect(screen.getByLabelText('cpu-limit')).toHaveValue('5')
  })

  it('restores server values after discarding changes', async () => {
    render(<ResourceConfigForm instanceId="first" />)

    fireEvent.change(screen.getByLabelText('cpu-limit'), { target: { value: '4' } })
    fireEvent.change(screen.getByLabelText('memory-limit'), { target: { value: '5' } })
    fireEvent.click(screen.getByRole('button', { name: 'discard' }))

    await waitFor(() => expect(mockAbortResourceConfigChanges).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(screen.getByLabelText('cpu-limit')).toHaveValue('2'))
    expect(screen.getByLabelText('memory-limit')).toHaveValue('3')
  })

  it('clears drafts after the confirm modal completes', async () => {
    render(<ResourceConfigForm instanceId="first" />)

    fireEvent.change(screen.getByLabelText('cpu-limit'), { target: { value: '4' } })
    fireEvent.change(screen.getByLabelText('memory-limit'), { target: { value: '5' } })

    expect(screen.getByLabelText('cpu-limit')).toHaveValue('4')
    expect(screen.getByLabelText('memory-limit')).toHaveValue('5')

    mockConfig = {
      dirty: false,
      resourceConfig: {
        cpuLimit: 2,
        memoryLimit: 3 * 1024 * 1024 * 1024,
      },
    }
    fireEvent.click(screen.getByRole('button', { name: 'apply' }))

    await waitFor(() => expect(screen.getByLabelText('cpu-limit')).toHaveValue('2'))
    expect(screen.getByLabelText('memory-limit')).toHaveValue('3')
  })
})
