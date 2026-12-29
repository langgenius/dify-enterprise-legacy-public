import { CredentialType } from '@/types/credential'
import type { ListCredentialItem } from '@/server/api/plugin_manager'
import { createCredentialPayload, createDisplayedCredentialGroups, getDialogErrorMessage, isLoadMoreCredentialRow, parseModelCredentialSchemas, parseToolCredentialSchemas } from '../credential-types'

const createCredential = (index: number): ListCredentialItem => ({
  id: `credential-${index}`,
  displayName: `Credential ${index}`,
  pluginId: 'plugin-id',
  pluginName: 'plugin-name',
  pluginVersion: '1.0.0',
  createdAt: '',
  updatedAt: '',
  allocateWorkspaces: [],
  usedWorkspaces: [],
  customerModelName: '',
  customerModelType: '',
  isAllTenant: false,
})

const credentialGroupKey = JSON.stringify(['plugin-id', 'plugin-name'])

describe('credential types', () => {
  it('parses valid model schemas and skips malformed schemas', () => {
    const schemas = parseModelCredentialSchemas({
      credential_form_schemas: [
        {
          variable: 'api_key',
          type: 'secret-input',
          label: {
            en_US: 'API Key',
          },
          required: true,
          show_on: [{
            variable: '__model_type',
            value: 'llm',
          }],
        },
        {
          variable: 'invalid',
          type: 'unsupported',
          label: {
            en_US: 'Invalid',
          },
          required: true,
        },
      ],
    })

    expect(schemas).toEqual([{
      variable: 'api_key',
      type: 'secret-input',
      label: {
        en_US: 'API Key',
      },
      required: true,
      default: undefined,
      placeholder: undefined,
      options: undefined,
      show_on: [{
        variable: '__model_type',
        value: 'llm',
      }],
      help: undefined,
      url: undefined,
    }])
  })

  it('only accepts tool schemas with an explicit name', () => {
    const schemas = parseToolCredentialSchemas([
      {
        name: 'token',
        type: 'text-input',
        label: {
          en_US: 'Token',
        },
        required: false,
      },
      {
        type: 'text-input',
        label: {
          en_US: 'Missing name',
        },
        required: false,
      },
    ])

    expect(schemas).toHaveLength(1)
    expect(schemas[0]?.name).toBe('token')
  })

  it('treats null optional model schema fields as absent', () => {
    const schemas = parseModelCredentialSchemas({
      credential_form_schemas: [{
        variable: 'api_key',
        type: 'secret-input',
        label: {
          en_US: 'API Key',
        },
        required: true,
        default: null,
        options: [],
        placeholder: null,
        max_length: 0,
        show_on: [],
      }],
    })

    expect(schemas).toEqual([{
      variable: 'api_key',
      type: 'secret-input',
      label: {
        en_US: 'API Key',
      },
      required: true,
      default: undefined,
      placeholder: undefined,
      options: [],
      show_on: [],
      help: undefined,
      url: undefined,
    }])
  })

  it('treats nullish optional tool schema fields as absent', () => {
    const schemas = parseToolCredentialSchemas([{
      name: 'api_key',
      type: 'secret-input',
      scope: null,
      required: true,
      default: null,
      options: null,
      multiple: false,
      label: {
        en_US: 'API Key',
      },
      help: undefined,
      url: undefined,
      placeholder: null,
    }])

    expect(schemas).toEqual([{
      name: 'api_key',
      type: 'secret-input',
      label: {
        en_US: 'API Key',
      },
      required: true,
      default: undefined,
      placeholder: undefined,
      options: undefined,
      show_on: undefined,
      help: undefined,
      url: undefined,
    }])
  })

  it('cleans plugin args while retaining the request fields', () => {
    const payload = createCredentialPayload({
      pluginId: 'plugin-id',
      pluginName: 'plugin-name',
      pluginIcon: 'icon',
      pluginVersion: '1.0.0',
      displayName: 'credential',
      pluginArgs: {
        apiKey: 'key',
        empty: '',
        nested: {
          empty: '',
          value: 'kept',
        },
      },
    }, CredentialType.CREDENTIAL_TYPE_PLUGIN)

    expect(payload).toMatchObject({
      pluginId: 'plugin-id',
      pluginName: 'plugin-name',
      pluginIcon: 'icon',
      pluginArgs: {
        apiKey: 'key',
        nested: { value: 'kept' },
      },
      type: CredentialType.CREDENTIAL_TYPE_PLUGIN,
    })
  })

  it('narrows dialog errors without treating other values as errors', () => {
    expect(getDialogErrorMessage({
      reason: 'DIALOG_ERROR',
      message: 'Invalid credentials',
    })).toBe('Invalid credentials')
    expect(getDialogErrorMessage({
      reason: 'DIALOG_ERROR',
    })).toBe('unknown error')
    expect(getDialogErrorMessage(new Error('network error'))).toBeUndefined()
  })

  it('adds a typed load-more row only when a group has more than five credentials', () => {
    const credentials = Array.from({ length: 6 }, (_, index) => ({
      id: `credential-${index}`,
      displayName: `Credential ${index}`,
      pluginId: 'plugin-id',
      pluginName: 'plugin-name',
      pluginVersion: '1.0.0',
      createdAt: '',
      updatedAt: '',
      allocateWorkspaces: [],
      usedWorkspaces: [],
      customerModelName: '',
      customerModelType: '',
      isAllTenant: false,
    }))
    const groups = createDisplayedCredentialGroups([{
      pluginId: 'plugin-id',
      pluginName: 'plugin-name',
      pluginIcon: 'icon',
      pluginIconDark: 'icon-dark',
      credentials,
    }])

    expect(groups[0]?.displayedData).toHaveLength(6)
    expect(groups[0]?.displayedData[5]).toMatchObject({
      id: 'load_more',
      pluginId: 'plugin-id',
      credentialGroupKey,
    })
  })

  it('keeps five or fewer credentials visible without a load-more row', () => {
    const credentials = Array.from({ length: 5 }, (_, index) => createCredential(index))
    const groups = createDisplayedCredentialGroups([{
      pluginId: 'plugin-id',
      pluginName: 'plugin-name',
      pluginIcon: 'icon',
      pluginIconDark: 'icon-dark',
      credentials,
    }])

    expect(groups[0]?.displayedData).toHaveLength(5)
    expect(groups[0]?.displayedData.some(row => isLoadMoreCredentialRow(row))).toBe(false)
  })

  it('expands a credential group when its plugin id is selected', () => {
    const credentials = Array.from({ length: 6 }, (_, index) => createCredential(index))
    const groups = createDisplayedCredentialGroups([{
      pluginId: 'plugin-id',
      pluginName: 'plugin-name',
      pluginIcon: 'icon',
      pluginIconDark: 'icon-dark',
      credentials,
    }], new Set([credentialGroupKey]))

    expect(groups[0]?.displayedData).toHaveLength(6)
    expect(groups[0]?.displayedData.some(row => isLoadMoreCredentialRow(row))).toBe(false)
  })

  it('creates an empty display for groups without credentials', () => {
    const groups = createDisplayedCredentialGroups([{
      pluginId: 'plugin-id',
      credentials: undefined,
      pluginName: undefined,
      pluginIcon: undefined,
      pluginIconDark: undefined,
    }])

    expect(groups[0]?.displayedData).toEqual([])
  })

  it('expands only the selected backend plugin group', () => {
    const credentials = Array.from({ length: 6 }, (_, index) => createCredential(index))
    const firstGroup = {
      pluginId: 'plugin-id',
      pluginName: 'plugin-name-v1',
      pluginIcon: 'icon',
      pluginIconDark: 'icon-dark',
      credentials,
    }
    const secondGroup = {
      ...firstGroup,
      pluginName: 'plugin-name-v2',
    }
    const groups = createDisplayedCredentialGroups([firstGroup, secondGroup], new Set([
      JSON.stringify([firstGroup.pluginId ?? '', firstGroup.pluginName ?? '']),
    ]))

    expect(groups[0]?.displayedData).toHaveLength(6)
    expect(groups[0]?.displayedData.some(row => isLoadMoreCredentialRow(row))).toBe(false)
    expect(groups[1]?.displayedData).toHaveLength(6)
    expect(groups[1]?.displayedData.some(row => isLoadMoreCredentialRow(row))).toBe(true)
  })
})
