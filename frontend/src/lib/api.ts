// Typed access to the Go backend. With `VITE_MOCK=1 npm run dev` the calls go
// to fixtures in mock.ts instead; production builds never contain the mock
// (import.meta.env.DEV is statically false there, so the import is dropped).
import * as App from '../../wailsjs/go/main/App'
import { ClipboardSetText, EventsOn } from '../../wailsjs/runtime/runtime'
import type { main } from '../../wailsjs/go/models'

export type Account = main.AccountDTO
export type Message = main.MessageDTO
export type MessageView = main.MessageView
export type Attachment = main.AttachmentDTO
export type CheckRow = main.CheckRow
export type ManualServer = main.ManualServer
export type ProxySettings = main.ProxySettings

export interface Backend {
  AddChecked(tokens: string[]): Promise<number>
  CheckBatch(text: string): Promise<CheckRow[]>
  CheckOne(email: string, password: string, manual: ManualServer | null): Promise<CheckRow>
  CopyText(text: string): Promise<boolean>
  GetProxy(): Promise<ProxySettings>
  ListAccounts(): Promise<Account[]>
  ListMessages(accountID: number): Promise<Message[]>
  OpenMessage(id: number): Promise<MessageView>
  OpenURL(url: string): Promise<void>
  Refresh(): Promise<void>
  RefreshAccount(id: number): Promise<void>
  RemoveAccount(id: number): Promise<void>
  SaveAttachment(messageID: number, index: number): Promise<void>
  SetProxy(p: ProxySettings): Promise<void>
  ShowImages(id: number, always: boolean): Promise<MessageView>
  UpdatePassword(id: number, password: string): Promise<CheckRow>
  on(event: string, cb: (...data: any[]) => void): () => void
}

const real: Backend = {
  AddChecked: App.AddChecked,
  CheckBatch: App.CheckBatch,
  // null means "detect the server automatically"
  CheckOne: (email, password, manual) => App.CheckOne(email, password, manual as main.ManualServer),
  CopyText: ClipboardSetText,
  GetProxy: App.GetProxy,
  ListAccounts: App.ListAccounts,
  ListMessages: App.ListMessages,
  OpenMessage: App.OpenMessage,
  OpenURL: App.OpenURL,
  Refresh: App.Refresh,
  RefreshAccount: App.RefreshAccount,
  RemoveAccount: App.RemoveAccount,
  SaveAttachment: App.SaveAttachment,
  SetProxy: (p) => App.SetProxy(p as main.ProxySettings),
  ShowImages: App.ShowImages,
  UpdatePassword: App.UpdatePassword,
  on: EventsOn,
}

const backend: Promise<Backend> =
  import.meta.env.DEV && import.meta.env.VITE_MOCK === '1'
    ? import('./mock').then((m) => m.createMock())
    : Promise.resolve(real)

export const addChecked = (tokens: string[]) => backend.then((b) => b.AddChecked(tokens))
export const checkBatch = (text: string) => backend.then((b) => b.CheckBatch(text))
export const checkOne = (email: string, password: string, manual: ManualServer | null = null) =>
  backend.then((b) => b.CheckOne(email, password, manual))
export const copyText = (text: string) => backend.then((b) => b.CopyText(text))
export const getProxy = () => backend.then((b) => b.GetProxy())
export const setProxy = (p: ProxySettings) => backend.then((b) => b.SetProxy(p))
export const listAccounts = () => backend.then((b) => b.ListAccounts())
export const listMessages = (accountID: number) => backend.then((b) => b.ListMessages(accountID))
export const openMessage = (id: number) => backend.then((b) => b.OpenMessage(id))
export const openURL = (url: string) => backend.then((b) => b.OpenURL(url))
export const refresh = () => backend.then((b) => b.Refresh())
export const refreshAccount = (id: number) => backend.then((b) => b.RefreshAccount(id))
export const removeAccount = (id: number) => backend.then((b) => b.RemoveAccount(id))
export const saveAttachment = (messageID: number, index: number) =>
  backend.then((b) => b.SaveAttachment(messageID, index))
export const showImages = (id: number, always: boolean) => backend.then((b) => b.ShowImages(id, always))
export const updatePassword = (id: number, password: string) =>
  backend.then((b) => b.UpdatePassword(id, password))

function on(event: string, cb: (...data: any[]) => void): () => void {
  let off: (() => void) | undefined
  let stopped = false
  backend.then((b) => {
    if (!stopped) off = b.on(event, cb)
  })
  return () => {
    stopped = true
    off?.()
  }
}

export const onAccountsChanged = (cb: () => void) => on('accounts:changed', () => cb())
export const onMessagesAdded = (cb: (ms: Message[]) => void) =>
  on('messages:added', (ms: Message[] | null) => cb(ms ?? []))
export const onMessagesRemoved = (cb: (accountID: number) => void) => on('messages:removed', cb)
export const onAccountChecked = (cb: (accountID: number) => void) => on('account:checked', cb)
export const onBatchRow = (cb: (row: CheckRow) => void) => on('batch:row', cb)

// Bound Go methods reject with the error text as a plain string.
export function errorText(e: unknown): string {
  if (typeof e === 'string') return e
  if (e instanceof Error) return e.message
  return 'Что-то пошло не так'
}
