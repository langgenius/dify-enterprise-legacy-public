import type { CredentialType, GeneralModel, ListCredentialGroupByPluginItem, ListCredentialItem, UpdateCredentialRequest } from '@/server/api/plugin_manager'
import { deepRemoveNullish } from '@/lib/utils'

export enum FormFieldType {
  INPUT = 'input',
  TEXT_INPUT = 'text-input',
  NUMBER_INPUT = 'number-input',
  SECRET_INPUT = 'secret-input',
  SELECT = 'select',
  RADIO = 'radio',
  BOOLEAN = 'boolean',
}

export type CredentialPluginArgs = Record<string, unknown>

type I18nText = Record<string, string>

type CredentialFormOption = {
  value: string
  label: I18nText
}

type CredentialFormCondition = {
  variable: string
  value: string
}

type CredentialFormSchema = {
  type: FormFieldType
  label: I18nText
  required: boolean
  default?: string | number | boolean
  placeholder?: I18nText
  options?: CredentialFormOption[]
  show_on?: CredentialFormCondition[]
  help?: I18nText
  url?: string
}

export type ModelCredentialFormSchema = CredentialFormSchema & {
  variable: string
}

export type ToolCredentialFormSchema = CredentialFormSchema & {
  name: string
}

export type CredentialFormValues = {
  id?: string
  pluginId: string
  pluginName: string
  pluginIcon: string
  pluginVersion: string
  displayName: string
  generalModel?: GeneralModel | ''
  __model_type?: string
  customerModelName?: string
  pluginArgs: CredentialPluginArgs
}

type CredentialPayload = {
  id?: string
  displayName: string | undefined
  pluginName: string | undefined
  pluginVersion: string | undefined
  pluginId: string | undefined
  pluginArgs: CredentialPluginArgs | undefined
  generalModel: GeneralModel | undefined
  customModelArgs: CredentialPluginArgs | undefined
  type: CredentialType
  customerModelName: string | undefined
  customerModelType: string | undefined
  pluginIcon?: string
  __model_type?: string
}

export type DisplayedCredentialRow = ListCredentialItem | LoadMoreCredentialRow

export type CredentialTableRow<TGroup extends ListCredentialGroupByPluginItem = ListCredentialGroupByPluginItem> = TGroup | DisplayedCredentialRow

export type DisplayedCredentialGroup<TGroup extends ListCredentialGroupByPluginItem = ListCredentialGroupByPluginItem> = TGroup & {
  displayedData: DisplayedCredentialRow[]
}

type LoadMoreCredentialRow = ListCredentialItem & {
  id: 'load_more'
  credentialGroupKey: string
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function getString(value: unknown): string | undefined {
  return typeof value === 'string' ? value : undefined
}

function getI18nText(value: unknown): I18nText | undefined {
  if (!isRecord(value))
    return undefined

  const entries = Object.entries(value)
  if (entries.some(([, text]) => typeof text !== 'string'))
    return undefined

  return Object.fromEntries(entries) as I18nText
}

function getConditions(value: unknown): CredentialFormCondition[] | undefined {
  if (!Array.isArray(value))
    return undefined

  const conditions = value.map((condition) => {
    if (!isRecord(condition))
      return undefined

    const variable = getString(condition.variable)
    const conditionValue = getString(condition.value)
    if (!variable || conditionValue === undefined)
      return undefined

    return {
      variable,
      value: conditionValue,
    }
  })

  return conditions.every(condition => condition !== undefined)
    ? conditions
    : undefined
}

function getOptions(value: unknown): CredentialFormOption[] | undefined {
  if (!Array.isArray(value))
    return undefined

  const options = value.map((option) => {
    if (!isRecord(option))
      return undefined

    const optionValue = getString(option.value)
    const label = getI18nText(option.label)
    if (optionValue === undefined || !label)
      return undefined

    return {
      value: optionValue,
      label,
    }
  })

  return options.every(option => option !== undefined)
    ? options
    : undefined
}

function getFormFieldType(value: unknown): FormFieldType | undefined {
  return Object.values(FormFieldType).includes(value as FormFieldType) ? value as FormFieldType : undefined
}

function parseCredentialFormSchema(value: unknown): CredentialFormSchema | undefined {
  if (!isRecord(value))
    return undefined

  const type = getFormFieldType(value.type)
  const label = getI18nText(value.label)
  if (!type || !label || typeof value.required !== 'boolean')
    return undefined

  const defaultValue = value.default ?? undefined
  if (defaultValue !== undefined && typeof defaultValue !== 'string' && typeof defaultValue !== 'number' && typeof defaultValue !== 'boolean')
    return undefined

  const placeholderValue = value.placeholder ?? undefined
  const optionsValue = value.options ?? undefined
  const showOnValue = value.show_on ?? undefined
  const helpValue = value.help ?? undefined
  const urlValue = value.url ?? undefined
  const placeholder = placeholderValue === undefined ? undefined : getI18nText(placeholderValue)
  const options = optionsValue === undefined ? undefined : getOptions(optionsValue)
  const showOn = showOnValue === undefined ? undefined : getConditions(showOnValue)
  const help = helpValue === undefined ? undefined : getI18nText(helpValue)
  const url = urlValue === undefined ? undefined : getString(urlValue)
  if ((placeholderValue !== undefined && !placeholder) || (optionsValue !== undefined && !options) || (showOnValue !== undefined && !showOn) || (helpValue !== undefined && !help) || (urlValue !== undefined && !url))
    return undefined

  return {
    type,
    label,
    required: value.required,
    default: defaultValue,
    placeholder,
    options,
    show_on: showOn,
    help,
    url,
  }
}

export function parseModelCredentialSchemas(value: unknown): ModelCredentialFormSchema[] {
  if (!isRecord(value) || !Array.isArray(value.credential_form_schemas))
    return []

  return value.credential_form_schemas.flatMap((schema) => {
    if (!isRecord(schema))
      return []

    const variable = getString(schema.variable)
    const parsedSchema = parseCredentialFormSchema(schema)
    return variable && parsedSchema ? [{
      ...parsedSchema,
      variable,
    }] : []
  })
}

export function parseToolCredentialSchemas(value: unknown): ToolCredentialFormSchema[] {
  if (!Array.isArray(value))
    return []

  return value.flatMap((schema) => {
    if (!isRecord(schema))
      return []

    const name = getString(schema.name)
    const parsedSchema = parseCredentialFormSchema(schema)
    return name && parsedSchema ? [{
      ...parsedSchema,
      name,
    }] : []
  })
}

export function getCredentialArg(args: CredentialPluginArgs, key: string): unknown {
  return args[key]
}

export function getDialogErrorMessage(error: unknown): string | undefined {
  if (!isRecord(error) || error.reason !== 'DIALOG_ERROR')
    return undefined

  return typeof error.message === 'string' && error.message ? error.message : 'unknown error'
}

export function createCredentialPayload(value: CredentialFormValues, type: CredentialType): CredentialPayload {
  const pluginArgs = deepRemoveNullish(value.pluginArgs)
  return {
    id: value.id || undefined,
    displayName: value.displayName || undefined,
    pluginName: value.pluginName || undefined,
    pluginVersion: value.pluginVersion || undefined,
    pluginId: value.pluginId || undefined,
    pluginArgs: isRecord(pluginArgs) ? pluginArgs : undefined,
    generalModel: value.generalModel || undefined,
    customModelArgs: undefined,
    type,
    customerModelName: value.customerModelName || undefined,
    customerModelType: value.__model_type || undefined,
    pluginIcon: value.pluginIcon || undefined,
    __model_type: value.__model_type || undefined,
  }
}

export function createUpdateCredentialPayload(value: CredentialFormValues, type: CredentialType): UpdateCredentialRequest {
  const { id, ...payload } = createCredentialPayload(value, type)
  return {
    ...payload,
    id: id ?? '',
  }
}

function createCredentialGroupKey(group: Pick<ListCredentialGroupByPluginItem, 'pluginId' | 'pluginName'>): string {
  return JSON.stringify([group.pluginId ?? '', group.pluginName ?? ''])
}

function createLoadMoreCredentialRow(group: ListCredentialGroupByPluginItem): LoadMoreCredentialRow {
  return {
    id: 'load_more',
    credentialGroupKey: createCredentialGroupKey(group),
    pluginId: group.pluginId,
    pluginName: 'load_more',
    pluginVersion: 'load_more',
    displayName: 'load_more',
    createdAt: '',
    updatedAt: '',
    allocateWorkspaces: [],
    usedWorkspaces: [],
    customerModelName: '',
    customerModelType: '',
    isAllTenant: false,
  }
}

export function createDisplayedCredentialGroups<TGroup extends ListCredentialGroupByPluginItem>(data: TGroup[], expandedGroupKeys: ReadonlySet<string> = new Set()): DisplayedCredentialGroup<TGroup>[] {
  return data.map((item) => {
    const credentials = item.credentials ?? []
    const credentialGroupKey = createCredentialGroupKey(item)
    const displayedData: DisplayedCredentialRow[] = expandedGroupKeys.has(credentialGroupKey)
      ? credentials
      : credentials.slice(0, 5)
    if (credentials.length > 5 && !expandedGroupKeys.has(credentialGroupKey))
      displayedData.push(createLoadMoreCredentialRow(item))

    return {
      ...item,
      displayedData,
    }
  })
}

export function isLoadMoreCredentialRow(row: DisplayedCredentialRow): row is LoadMoreCredentialRow {
  return row.id === 'load_more'
}

export function isDisplayedCredentialGroup<TGroup extends ListCredentialGroupByPluginItem>(row: CredentialTableRow<TGroup>): row is DisplayedCredentialGroup<TGroup> {
  return 'displayedData' in row
}

export function isCredentialItem<TGroup extends ListCredentialGroupByPluginItem>(row: CredentialTableRow<TGroup>): row is DisplayedCredentialRow {
  return !isDisplayedCredentialGroup(row)
}
