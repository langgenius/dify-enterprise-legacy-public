import { render, screen, waitFor } from '@testing-library/react'
import { useObjectUrl } from '../use-object-url'

const createObjectURL = jest.fn()
const revokeObjectURL = jest.fn()

function ObjectUrlPreview({ blob }: { blob?: Blob }) {
  const url = useObjectUrl(blob)
  return <span data-testid="object-url">{url}</span>
}

describe('useObjectUrl', () => {
  beforeEach(() => {
    createObjectURL.mockReset()
    revokeObjectURL.mockReset()
    Object.defineProperty(URL, 'createObjectURL', {
      configurable: true,
      value: createObjectURL,
    })
    Object.defineProperty(URL, 'revokeObjectURL', {
      configurable: true,
      value: revokeObjectURL,
    })
  })

  it('replaces and revokes object URLs with the blob lifecycle', async () => {
    const firstBlob = new Blob(['first'])
    const secondBlob = new Blob(['second'])
    createObjectURL.mockReturnValueOnce('blob:first').mockReturnValueOnce('blob:second')

    const { rerender, unmount } = render(<ObjectUrlPreview blob={firstBlob} />)

    await waitFor(() => expect(screen.getByTestId('object-url')).toHaveTextContent('blob:first'))

    rerender(<ObjectUrlPreview blob={secondBlob} />)

    await waitFor(() => expect(screen.getByTestId('object-url')).toHaveTextContent('blob:second'))
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:first')

    unmount()

    expect(revokeObjectURL).toHaveBeenCalledWith('blob:second')
  })

  it('does not create an object URL without a blob', () => {
    render(<ObjectUrlPreview />)

    expect(createObjectURL).not.toHaveBeenCalled()
    expect(screen.getByTestId('object-url')).toBeEmptyDOMElement()
  })
})
