<script lang="ts">
  import { onMount, tick } from 'svelte'
  import AddDialog from './lib/AddDialog.svelte'
  import * as api from './lib/api'
  import type { Account, Message, MessageView, ProxySettings } from './lib/api'
  import ChipBar from './lib/ChipBar.svelte'
  import ConfirmDialog from './lib/ConfirmDialog.svelte'
  import EmptyState from './lib/EmptyState.svelte'
  import MessageList from './lib/MessageList.svelte'
  import ProxyDialog from './lib/ProxyDialog.svelte'
  import Reader from './lib/Reader.svelte'
  import { formatClock } from './lib/time'

  const LIST_LIMIT = 500

  let accounts = $state<Account[]>([])
  let accountsLoaded = $state(false)
  let filter = $state(0) // 0 = all mailboxes
  let messages = $state<Message[]>([])
  let listLoading = $state(true)
  let updatedAt = $state<Date | null>(null)
  let now = $state(new Date())

  let selectedId = $state<number | null>(null)
  let openedMessage = $state<Message | null>(null)
  const openedId = $derived(openedMessage?.ID ?? null)
  let view = $state<MessageView | null>(null)
  let viewLoading = $state(false)
  let viewError = $state('')

  let removing = $state<Account | null>(null)
  let notice = $state('')

  let addOpen = $state(false)
  export function openAddDialog() {
    addOpen = true
  }
  async function closeAddDialog() {
    addOpen = false
    await tick()
    document.getElementById('add-chip')?.focus()
  }

  let proxy = $state<ProxySettings | null>(null)
  let proxyOpen = $state(false)
  async function loadProxy() {
    try {
      proxy = await api.getProxy()
    } catch (e) {
      showError(e)
    }
  }
  async function closeProxyDialog() {
    proxyOpen = false
    await tick()
    document.getElementById('proxy-chip')?.focus()
  }

  const filterAccount = $derived(accounts.find((a) => a.ID === filter))
  const title = $derived(filterAccount ? filterAccount.Email : 'Все ящики')
  const updated = $derived(
    updatedAt === null
      ? ''
      : now.getTime() - updatedAt.getTime() < 60_000
        ? 'обновлено только что'
        : `обновлено ${formatClock(updatedAt)}`,
  )

  // Manual refresh of the shown mailbox (or all of them). The button spins
  // until every target reports account:checked, or 30 s pass.
  let refreshing = $state<number[]>([])
  let refreshTimer: ReturnType<typeof setTimeout> | undefined
  const refreshTargets = $derived(
    accounts.filter((a) => (filter === 0 || a.ID === filter) && !a.Paused).map((a) => a.ID),
  )

  async function startRefresh() {
    if (refreshing.length > 0 || refreshTargets.length === 0) return
    refreshing = refreshTargets
    clearTimeout(refreshTimer)
    refreshTimer = setTimeout(() => (refreshing = []), 30_000)
    try {
      if (filter === 0) await api.refresh()
      else await api.refreshAccount(filter)
    } catch (e) {
      refreshing = []
      showError(e)
    }
  }

  function onChecked(accountID: number) {
    const shown = filter === 0 || filter === accountID
    if (shown && !accounts.find((a) => a.ID === accountID)?.ErrShort) {
      updatedAt = new Date()
      now = updatedAt
    }
    if (!refreshing.includes(accountID)) return
    refreshing = refreshing.filter((id) => id !== accountID)
    if (refreshing.length === 0) clearTimeout(refreshTimer)
  }

  function byDateDesc(a: Message, b: Message) {
    return b.Date.localeCompare(a.Date) || b.ID - a.ID
  }

  function showError(e: unknown) {
    notice = api.errorText(e)
  }

  async function loadAccounts() {
    try {
      accounts = await api.listAccounts()
      accountsLoaded = true
      if (filter !== 0 && !accounts.some((a) => a.ID === filter)) filter = 0
      // A removed or paused mailbox will not report back.
      if (refreshing.length > 0)
        refreshing = refreshing.filter((id) => accounts.some((a) => a.ID === id && !a.Paused))
    } catch (e) {
      showError(e)
    }
  }

  let listToken = 0
  async function loadMessages() {
    const token = ++listToken
    const accountID = filter
    listLoading = true
    try {
      const ms = await api.listMessages(accountID)
      if (token !== listToken) return
      messages = ms.sort(byDateDesc)
      updatedAt = new Date()
      now = new Date()
    } catch (e) {
      if (token === listToken) showError(e)
    } finally {
      if (token === listToken) listLoading = false
    }
  }

  function selectFilter(id: number) {
    if (id === filter) return
    filter = id
  }

  $effect(() => {
    void filter
    loadMessages()
  })

  function onAdded(added: Message[]) {
    updatedAt = new Date()
    now = updatedAt
    const fresh = added.filter((m) => filter === 0 || m.AccountID === filter)
    if (fresh.length === 0) return
    const ids = new Set(fresh.map((m) => m.ID))
    messages = [...fresh, ...messages.filter((m) => !ids.has(m.ID))].sort(byDateDesc).slice(0, LIST_LIMIT)
  }

  function onRemoved(accountID: number) {
    messages = messages.filter((m) => m.AccountID !== accountID)
    if (openedMessage?.AccountID === accountID) {
      openedMessage = null
      view = null
      viewError = ''
    }
    if (selectedId !== null && !messages.some((m) => m.ID === selectedId)) selectedId = null
    if (filter === accountID) filter = 0
  }

  let openToken = 0
  async function open(m: Message) {
    selectedId = m.ID
    if (openedId === m.ID && view) return
    const token = ++openToken
    openedMessage = m
    viewLoading = true
    viewError = ''
    try {
      const v = await api.openMessage(m.ID)
      if (token !== openToken) return
      view = v
      const i = messages.findIndex((x) => x.ID === m.ID)
      if (i >= 0) messages[i].Read = true
    } catch (e) {
      if (token !== openToken) return
      view = null
      viewError = api.errorText(e)
    } finally {
      if (token === openToken) viewLoading = false
    }
  }

  async function showImages(always: boolean) {
    if (!view) return
    const id = view.ID
    try {
      const v = await api.showImages(id, always)
      if (view?.ID === id) view = v
    } catch (e) {
      showError(e)
    }
  }

  async function save(index: number) {
    if (!view) return
    try {
      await api.saveAttachment(view.ID, index)
    } catch (e) {
      showError(e)
    }
  }

  async function openURL(url: string) {
    try {
      await api.openURL(url)
    } catch (e) {
      showError(e)
    }
  }

  async function confirmRemove() {
    const a = removing
    removing = null
    if (!a) return
    try {
      await api.removeAccount(a.ID)
    } catch (e) {
      showError(e)
    }
  }

  onMount(() => {
    loadAccounts()
    loadProxy()
    const offs = [
      api.onAccountsChanged(loadAccounts),
      api.onMessagesAdded(onAdded),
      api.onMessagesRemoved(onRemoved),
      api.onAccountChecked(onChecked),
    ]
    const clock = setInterval(() => (now = new Date()), 30_000)
    return () => {
      offs.forEach((off) => off())
      clearInterval(clock)
      clearTimeout(refreshTimer)
    }
  })
</script>

<div class="app">
  <ChipBar
    {accounts}
    {filter}
    {proxy}
    onSelect={selectFilter}
    onRemove={(a) => (removing = a)}
    onAdd={openAddDialog}
    onProxy={() => (proxyOpen = true)}
  />

  {#if notice}
    <div class="notice" role="alert">
      <span>{notice}</span>
      <button aria-label="Закрыть сообщение" onclick={() => (notice = '')}>
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
          <path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
        </svg>
      </button>
    </div>
  {/if}

  {#if accountsLoaded && accounts.length === 0}
    <EmptyState onAdd={openAddDialog} />
  {:else}
    <div class="panes">
      <MessageList
        {messages}
        {title}
        {updated}
        {selectedId}
        {now}
        loading={listLoading}
        onSelect={(m) => (selectedId = m.ID)}
        onOpen={open}
        refreshing={refreshing.length > 0}
        canRefresh={refreshTargets.length > 0}
        onRefresh={startRefresh}
      />
      <Reader
        message={openedMessage}
        {view}
        loading={viewLoading}
        error={viewError}
        {now}
        onShowImages={showImages}
        onSave={save}
        onOpenURL={openURL}
      />
    </div>
  {/if}
</div>

<ConfirmDialog
  open={removing !== null}
  title="Удалить {removing?.Email ?? ''}?"
  text="Из haikuclient будут удалены ящик и сохранённые письма. На сервере ничего не изменится."
  confirmLabel="Удалить"
  onConfirm={confirmRemove}
  onCancel={() => (removing = null)}
/>

{#if addOpen}
  <AddDialog onClose={closeAddDialog} />
{/if}

{#if proxyOpen && proxy}
  <ProxyDialog current={proxy} onClose={closeProxyDialog} onSaved={loadProxy} />
{/if}

<style>
  .app {
    height: 100%;
    display: flex;
    flex-direction: column;
    min-width: 800px;
  }
  .panes {
    flex: 1;
    min-height: 0;
    display: flex;
  }
  .notice {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 12px 8px 16px;
    background: #2a1d19;
    border-bottom: 1px solid #5a3328;
    color: var(--error);
    font-size: 13px;
  }
  .notice button {
    width: 24px;
    height: 24px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: transparent;
    color: var(--error);
    display: flex;
    align-items: center;
    justify-content: center;
  }
</style>
