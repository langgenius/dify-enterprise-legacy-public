import { formatMillicores, parseCpuInput } from '../cpu'

describe('CPU input', () => {
  test.each([
    ['0.1', 100],
    ['0.125', 125],
    ['1.', 1000],
    ['2', 2000],
    ['2147483.647', 2_147_483_647],
  ])('parses %s exactly', (value, expected) => {
    expect(parseCpuInput(value)).toBe(expected)
  })

  test.each([
    '',
    '.',
    '.1',
    '0.099',
    '0.1004',
    '1e3',
    '-1',
    '2147483.648',
  ])('rejects %s', (value) => {
    expect(parseCpuInput(value)).toBeUndefined()
  })

  test.each([
    [100, '0.1'],
    [125, '0.125'],
    [1000, '1'],
    [1125, '1.125'],
  ])('formats %d millicores', (value, expected) => {
    expect(formatMillicores(value)).toBe(expected)
  })
})
