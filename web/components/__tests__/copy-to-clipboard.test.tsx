import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import CopyToClipboard from '../copy-to-clipboard'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => ({
      copy: 'Copy',
      copied: 'Copied',
    }[key] ?? key),
  }),
}))

jest.mock('sonner', () => ({ toast: { error: jest.fn() } }))

afterEach(() => jest.restoreAllMocks())

describe('CopyToClipboard', () => {
  it('copies on click without submitting a surrounding form', async () => {
    const user = userEvent.setup()
    const writeText = jest.spyOn(navigator.clipboard, 'writeText')
    const onSubmit = jest.fn(event => event.preventDefault())
    render(<form onSubmit={onSubmit}><CopyToClipboard value="app-1" /></form>)

    await user.click(screen.getByRole('button', { name: 'Copy' }))

    expect(writeText).toHaveBeenCalledWith('app-1')
    expect(screen.getByRole('button', { name: 'Copied' })).toBeInTheDocument()
    expect(onSubmit).not.toHaveBeenCalled()
  })

  it.each(['{Enter}', ' '])('copies using the keyboard with %s', async (key) => {
    const user = userEvent.setup()
    const writeText = jest.spyOn(navigator.clipboard, 'writeText')
    render(<CopyToClipboard value="app-1" />)

    await user.tab()
    expect(screen.getByRole('button', { name: 'Copy' })).toHaveFocus()
    await user.keyboard(key)

    expect(writeText).toHaveBeenCalledWith('app-1')
    expect(screen.getByRole('button', { name: 'Copied' })).toBeInTheDocument()
  })

  it('only reports success after the write succeeds', async () => {
    const user = userEvent.setup()
    let completeWrite!: () => void
    jest.spyOn(navigator.clipboard, 'writeText').mockReturnValue(new Promise<void>((resolve) => {
      completeWrite = resolve
    }))
    render(<CopyToClipboard value="app-1" />)

    await user.click(screen.getByRole('button', { name: 'Copy' }))
    expect(screen.queryByRole('button', { name: 'Copied' })).not.toBeInTheDocument()

    await act(async () => completeWrite())
    expect(screen.getByRole('button', { name: 'Copied' })).toBeInTheDocument()
  })

  it('allows another attempt after a clipboard error', async () => {
    const user = userEvent.setup()
    const writeText = jest.spyOn(navigator.clipboard, 'writeText')
      .mockRejectedValueOnce(new Error('Permission denied'))
      .mockResolvedValueOnce()
    render(<CopyToClipboard value="app-1" />)

    await user.click(screen.getByRole('button', { name: 'Copy' }))
    expect(toast.error).toHaveBeenCalledWith('Failed to copy to clipboard')
    await user.click(screen.getByRole('button', { name: 'Copy' }))

    expect(writeText).toHaveBeenCalledTimes(2)
    expect(screen.getByRole('button', { name: 'Copied' })).toBeInTheDocument()
  })
})
