import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import AddMemberGroupDialog from '../add-member-group-dialog'

type MockGroup = {
  id: string,
  name: string,
  groupSize: number
}

let mockRootGroups: MockGroup[] = []
const mockUpdateGroups = jest.fn().mockResolvedValue(undefined)

const makeGroups = (...names: string[]): MockGroup[] =>
  names.map(name => ({
    id: name,
    name,
    groupSize: 0,
  }))

jest.mock('../../../../services/groups', () => ({
  useGetRootGroups: () => ({
    isPending: false,
    data: { groups: mockRootGroups },
  }),
  useUpdateGroups: () => ({
    isPending: false,
    mutateAsync: mockUpdateGroups,
  }),
  useCreateNewGroups: () => ({
    isPending: false,
    mutateAsync: jest.fn(),
  }),
  useDeleteGroups: () => ({
    isPending: false,
    mutateAsync: jest.fn(),
  }),
}))

jest.mock('ahooks', () => ({
  useDebounceFn: (fn: (...args: unknown[]) => unknown) => ({ run: fn }),
}))

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

jest.mock('sonner', () => ({
  toast: {
    success: jest.fn(),
    warning: jest.fn(),
  },
}))

jest.mock('../../../../context/global-context', () => ({
  useGlobalStore: (selector: (state: { scimSettings: { enabled: boolean } }) => unknown) =>
    selector({ scimSettings: { enabled: false } }),
}))

jest.mock('react-sortablejs', () => ({
  ReactSortable: ({ list, setList, onUpdate, children }: {
    list: MockGroup[],
    setList: (next: MockGroup[]) => void,
    onUpdate: () => void,
    children: React.ReactNode,
  }) => (
    <div>
      <button
        type="button"
        onClick={() => {
          setList([...list.slice(1), list[0]])
          onUpdate()
        }}
      >
        reorder
      </button>
      {children}
    </div>
  ),
}))

describe('AddMemberGroupDialog reorder draft', () => {
  beforeEach(() => {
    mockRootGroups = makeGroups('A', 'B')
    mockUpdateGroups.mockReset().mockResolvedValue(undefined)
  })

  it('releases the draft after a reorder is persisted so later refetches surface', async () => {
    mockUpdateGroups.mockImplementation(async () => {
      mockRootGroups = makeGroups('B', 'A')
    })

    const { rerender } = render(<AddMemberGroupDialog />)
    fireEvent.click(screen.getByRole('button', { name: 'manageButton' }))

    fireEvent.click(screen.getByRole('button', { name: 'reorder' }))
    await waitFor(() => expect(mockUpdateGroups).toHaveBeenCalledTimes(1))

    mockRootGroups = makeGroups('B', 'A', 'C')
    rerender(<AddMemberGroupDialog />)

    await waitFor(() => expect(screen.getByText(/^C\(0\)$/)).toBeInTheDocument())
  })
})
