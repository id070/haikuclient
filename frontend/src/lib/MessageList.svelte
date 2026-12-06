<script lang="ts">
  import type { Message } from './api'
  import { formatListTime } from './time'

  interface Props {
    messages: Message[]
    title: string
    updated: string
    selectedId: number | null
    now: Date
    loading: boolean
    onSelect: (m: Message) => void
    onOpen: (m: Message) => void
    refreshing: boolean
    canRefresh: boolean
    onRefresh: () => void
  }
  let {
    messages,
    title,
    updated,
    selectedId,
    now,
    loading,
    onSelect,
    onOpen,
    refreshing,
    canRefresh,
    onRefresh,
  }: Props = $props()

  let list = $state<HTMLUListElement>()

  // With nothing focused (e.g. after a click into the letter), arrows still drive the list.
  function onWindowKey(e: KeyboardEvent) {
    if (e.target !== document.body || e.defaultPrevented) return
    if (e.key === 'Enter') {
      const m = messages.find((x) => x.ID === selectedId)
      if (m) {
        e.preventDefault()
        onOpen(m)
      }
      return
    }
    move(e)
  }

  function move(e: KeyboardEvent) {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp' && e.key !== 'Home' && e.key !== 'End') return
    if (messages.length === 0) return
    e.preventDefault()
    let i = messages.findIndex((m) => m.ID === selectedId)
    if (e.key === 'Home') i = 0
    else if (e.key === 'End') i = messages.length - 1
    else if (i < 0) i = 0
    else i = Math.max(0, Math.min(messages.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))
    const m = messages[i]
    onSelect(m)
    const btn = list?.querySelector<HTMLButtonElement>(`[data-id="${m.ID}"]`)
    btn?.focus()
    btn?.scrollIntoView({ block: 'nearest' })
  }

  // Only the selected row (or the first one) is in the tab order; arrows move within the list.
  const tabId = $derived(messages.some((m) => m.ID === selectedId) ? selectedId : (messages[0]?.ID ?? null))
</script>

<svelte:window onkeydown={onWindowKey} />

<section class="list" aria-label="Письма">
  <div class="head">
    <h1>{title}</h1>
    <div class="status">
      {#if refreshing}
        <span class="updated" role="status">проверяю…</span>
      {:else if updated}
        <span class="updated">{updated}</span>
      {/if}
      <button
        class="refresh"
        class:spin={refreshing}
        aria-label={title === 'Все ящики' ? 'Обновить все ящики' : `Обновить ${title}`}
        title={canRefresh ? 'Обновить' : 'Ящик остановлен — проверьте пароль'}
        disabled={!canRefresh || refreshing}
        onclick={onRefresh}
      >
        <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
          <path
            d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3.2h-3.2"
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
      </button>
    </div>
  </div>

  {#if messages.length === 0}
    <p class="none">{loading ? '' : 'Писем пока нет'}</p>
  {:else}
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <ul bind:this={list} onkeydown={move}>
      {#each messages as m (m.ID)}
        <li>
          <button
            class="row"
            class:unread={!m.Read}
            class:selected={m.ID === selectedId}
            data-id={m.ID}
            tabindex={m.ID === tabId ? 0 : -1}
            aria-current={m.ID === selectedId ? 'true' : undefined}
            onfocus={() => onSelect(m)}
            onclick={() => onOpen(m)}
          >
            <span class="avatar" style:background={m.Color} aria-hidden="true">{m.Initials}</span>
            <span class="line">
              <span class="from">{m.FromName || m.FromAddr}</span>
              <span class="subj">— {m.Subject}</span>
            </span>
            <span class="time">{formatListTime(m.Date, now)}</span>
            <span class="to">
              {m.AccountEmail}
              {#if m.Junk}<span class="junk">спам</span>{/if}
            </span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .list {
    flex: 0 0 440px;
    min-height: 0;
    display: flex;
    flex-direction: column;
    border-right: 1px solid var(--border);
  }
  .head {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 12px 16px;
    border-bottom: 1px solid var(--border);
  }
  h1 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .status {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .refresh {
    all: unset;
    display: grid;
    place-items: center;
    width: 26px;
    height: 26px;
    border-radius: 6px;
    color: var(--text-2);
    cursor: pointer;
  }
  .refresh:hover:not(:disabled) {
    background: var(--hover);
    color: var(--text);
  }
  .refresh:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .refresh:disabled {
    cursor: default;
    opacity: 0.45;
  }
  .refresh.spin {
    opacity: 1;
    color: var(--accent);
  }
  .refresh.spin svg {
    animation: spin 0.9s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .refresh.spin svg {
      animation: none;
    }
  }
  .updated {
    flex: none;
    font-size: 12px;
    color: var(--text-2);
  }
  .none {
    margin: 0;
    padding: 28px 16px;
    color: var(--text-2);
    text-align: center;
  }

  ul {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .row {
    width: 100%;
    display: grid;
    grid-template-columns: 28px minmax(0, 1fr) auto;
    gap: 2px 10px;
    padding: 10px 16px;
    border: 0;
    border-bottom: 1px solid #1f2226;
    background: transparent;
    color: #c9c6c0;
    text-align: left;
  }
  .row:hover {
    background: var(--hover);
  }
  .row.selected {
    background: var(--selected);
  }
  .row:focus-visible {
    outline-offset: -2px;
  }

  .avatar {
    grid-row: span 2;
    width: 28px;
    height: 28px;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 11px;
    font-weight: 700;
    color: var(--bg);
  }
  .line {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .unread .from {
    font-weight: 600;
  }
  .unread,
  .selected {
    color: #f4f2ee;
  }
  .subj {
    color: var(--text-2);
  }
  .time {
    font-size: 12px;
    color: var(--text-2);
    font-variant-numeric: tabular-nums;
  }
  .to {
    grid-column: span 2;
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12px;
    color: var(--text-3);
    min-width: 0;
  }
  .selected .to {
    color: #9a968f;
  }
  .junk {
    padding: 0 6px;
    border-radius: 4px;
    border: 1px solid #5a3328;
    color: var(--error);
    font-size: 11px;
    font-weight: 500;
    line-height: 16px;
  }
</style>
