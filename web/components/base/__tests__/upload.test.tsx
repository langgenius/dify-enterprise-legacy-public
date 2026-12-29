import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import Upload from '../upload'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => ({
      upload: 'Upload',
      remove: 'Remove',
    }[key] ?? key),
  }),
}))

jest.mock('sonner', () => ({
  toast: { error: jest.fn() },
}))

describe('Upload', () => {
  it('supports selecting a file through the labelled file input', async () => {
    const onSuccess = jest.fn()
    const user = userEvent.setup()
    const file = new File(['image'], 'logo.png', { type: 'image/png' })

    render(<Upload onSuccess={onSuccess} />)

    await user.upload(screen.getByLabelText('Upload'), file)

    await waitFor(() => expect(onSuccess).toHaveBeenCalledWith(expect.stringContaining('data:')))
  })

  it('allows selecting the same file again after rejecting it', async () => {
    const onSuccess = jest.fn()
    const user = userEvent.setup()
    const file = new File(['large image'], 'logo.png', { type: 'image/png' })

    render(<Upload onSuccess={onSuccess} size={1} />)

    const input = screen.getByLabelText('Upload')
    await user.upload(input, file)
    await user.upload(input, file)

    expect(onSuccess).not.toHaveBeenCalled()
    expect(toast.error).toHaveBeenCalledTimes(2)
  })

  it('supports removing an uploaded file with the keyboard', async () => {
    const onSuccess = jest.fn()
    const user = userEvent.setup()

    render(<Upload value='data:image/png;base64,abc' onSuccess={onSuccess} />)

    const removeButton = screen.getByRole('button', { name: 'Remove' })
    removeButton.focus()
    await user.keyboard('{Enter}')

    expect(onSuccess).toHaveBeenCalledWith('')
  })
})
