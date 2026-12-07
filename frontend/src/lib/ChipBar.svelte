<script lang="ts">
  import { tick } from 'svelte'
  import { errorText, updatePassword, type Account, type ProxySettings } from './api'

  interface Props {
    accounts: Account[]
    filter: number
    onSelect: (accountID: number) => void
    onRemove: (account: Account) => void
    onAdd: () => void
    proxy: ProxySettings | null
    onProxy: () => void
  }
  let { accounts, filter, onSelect, onRemove, onAdd, proxy, onProxy }: Props = $props()

  const proxyOn = $derived(proxy !== null && proxy.Type !== 'none')
  const proxyLabel = $derived(
    proxy?.Broken
      ? 'Прокси: ошибка'
      : proxyOn
        ? `${proxy!.Type === 'socks5' ? 'SOCKS5' : 'HTTP'} · ${proxy!.Host}:${proxy!.Port}`
        : 'Без прокси',
  )

  const totalUnread = $derived(accounts.reduce((n, a) => n + a.Unread, 0))

  // Password popover for a mailbox in error.
  let popoverFor = $state<number | null>(null)
  let password = $state('')
  let checking = $state(false)
  let checkError = $state('')
  let passwordInput = $state<HTMLInputElement>()
  const popoverAccount = $derived(accounts.find((a) => a.ID === popoverFor))

  async function chipClick(a: Account) {
    onSelect(a.ID)
    if (!a.ErrShort) {
      popoverFor = null
      return
    }
    if (popoverFor === a.ID) {
      closePopover()
      return
    }
    popoverFor = a.ID
    password = ''
    checkError = ''
    await tick()
    passwordInput?.focus()
  }

  function closePopover(returnFocus = false) {
    const id = popoverFor
    popoverFor = null
    checking = false
    if (returnFocus && id !== null) document.getElementById(`chip-${id}`)?.focus()
  }

  async function recheck(e: SubmitEvent) {
    e.preventDefault()
    const a = popoverAccount
    if (!a || checking) return
    checking = true
    checkError = ''
    try {
      const row = await updatePassword(a.ID, password)
      if (popoverFor !== a.ID) return
      if (row.Status === 'ok') {
        password = ''
        closePopover(true)
      } else {
        checkError = row.Message
      }
    } catch (err) {
      checkError = errorText(err)
    } finally {
      checking = false
    }
  }

  function onWindowPointer(e: PointerEvent) {
    if (popoverFor === null) return
    const el = e.target as Element | null
    if (el?.closest?.(`[data-chip="${popoverFor}"]`)) return
    closePopover()
  }

  function onWindowKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && popoverFor !== null) {
      e.preventDefault()
      closePopover(true)
    }
  }

  $effect(() => {
    // The mailbox was removed or its error went away while the popover was open.
    if (popoverFor !== null && !popoverAccount?.ErrShort) popoverFor = null
  })
</script>

<svelte:window onpointerdown={onWindowPointer} onkeydown={onWindowKey} />

<div class="bar" role="toolbar" aria-label="Ящики">
  <button class="all" class:active={filter === 0} aria-pressed={filter === 0} onclick={() => onSelect(0)}>
    Все · {totalUnread}
  </button>

  {#each accounts as a (a.ID)}
    {@const err = a.ErrShort !== ''}
    <div class="chip" class:err class:active={filter === a.ID} data-chip={a.ID}>
      <button
        id="chip-{a.ID}"
        class="pick"
        aria-pressed={filter === a.ID}
        aria-expanded={err ? popoverFor === a.ID : undefined}
        aria-controls={err ? `pop-${a.ID}` : undefined}
        onclick={() => chipClick(a)}
      >
        <span class="avatar" style:background={err ? '#80848B' : a.Color} aria-hidden="true">{a.Initials}</span>
        <span class="addr">{a.Email}</span>
        {#if err}
          <span class="errshort">{a.ErrShort}</span>
        {:else if a.Unread > 0}
          <span class="count" aria-label="непрочитанных: {a.Unread}">{a.Unread}</span>
        {/if}
      </button>
      <button class="remove" aria-label="Удалить ящик {a.Email}" onclick={() => onRemove(a)}>
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
          <path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
        </svg>
      </button>

      {#if popoverFor === a.ID}
        <div class="popover" id="pop-{a.ID}" role="dialog" aria-label="Ошибка ящика {a.Email}">
        <form onsubmit={recheck}>
          <p class="full">{a.ErrFull || a.ErrShort}</p>
          <label for="pw-{a.ID}">Пароль</label>
          <input
            id="pw-{a.ID}"
            type="password"
            autocomplete="new-password"
            bind:value={password}
            bind:this={passwordInput}
            aria-invalid={checkError !== ''}
            aria-describedby={checkError ? `pw-err-${a.ID}` : undefined}
          />
          {#if checkError}
            <p class="checkerr" id="pw-err-{a.ID}" role="alert">{checkError}</p>
          {/if}
          <button type="submit" class="primary" disabled={checking || password === ''} aria-busy={checking}>
            Проверить снова
          </button>
        </form>
        </div>
      {/if}
    </div>
  {/each}

  <button id="add-chip" class="add" onclick={onAdd}>+ Добавить</button>

  <button
    id="proxy-chip"
    class="proxy"
    class:on={proxyOn}
    class:broken={proxy?.Broken}
    title="Настройки прокси"
    aria-label="Прокси: {proxyLabel}"
    onclick={onProxy}
  >
    <svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true">
      <circle cx="7" cy="7" r="5.6" fill="none" stroke="currentColor" stroke-width="1.3" />
      <path d="M1.6 7h10.8M7 1.4c1.6 1.6 2.3 3.5 2.3 5.6S8.6 11 7 12.6M7 1.4C5.4 3 4.7 4.9 4.7 7S5.4 11 7 12.6" fill="none" stroke="currentColor" stroke-width="1.1" />
    </svg>
    <span>{proxyLabel}</span>
  </button>
</div>

<style>
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    padding: 12px 16px;
    background: var(--panel);
    border-bottom: 1px solid var(--border);
  }

  .all {
    height: 36px;
    padding: 0 14px;
    border-radius: 18px;
    border: 1px solid var(--chip-border);
    background: var(--chip);
    color: var(--text);
    font-weight: 600;
  }
  .all.active {
    border-color: var(--accent);
    background: var(--accent);
    color: var(--bg);
  }
  .all:not(.active):hover {
    background: var(--hover);
  }

  .chip {
    position: relative;
    height: 36px;
    box-sizing: border-box;
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 0 6px 0 4px;
    border-radius: 18px;
    border: 1px solid var(--chip-border);
    background: var(--chip);
  }
  .chip.err {
    border-color: #5a3328;
  }
  .chip.active {
    border-color: var(--accent);
    background: var(--selected);
  }

  .pick {
    height: 30px;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 4px 0 0;
    border: 0;
    border-radius: 15px;
    background: transparent;
    color: var(--text);
  }
  .chip.err .addr {
    color: var(--text-2);
  }
  .chip:not(.active):has(.pick:hover) {
    background: var(--hover);
  }

  .avatar {
    width: 28px;
    height: 28px;
    flex: none;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 11px;
    font-weight: 700;
    color: var(--bg);
  }
  .count {
    font-size: 12px;
    font-weight: 600;
    color: var(--accent);
  }
  .errshort {
    font-size: 12px;
    font-weight: 500;
    color: var(--error);
  }

  .remove {
    width: 24px;
    height: 24px;
    border: 0;
    border-radius: 50%;
    background: transparent;
    color: var(--text-3);
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 0;
  }
  .remove:hover {
    background: #33373e;
    color: var(--text);
  }

  .add {
    height: 36px;
    padding: 0 14px;
    border-radius: 18px;
    border: 1px dashed #4a4f57;
    background: transparent;
    color: var(--accent);
    font-weight: 600;
  }
  .add:hover {
    border-color: var(--accent);
  }

  .proxy {
    margin-left: auto;
    height: 36px;
    max-width: 280px;
    padding: 0 14px 0 12px;
    display: flex;
    align-items: center;
    gap: 8px;
    border-radius: 18px;
    border: 1px solid var(--chip-border);
    background: transparent;
    color: var(--text-3);
    font-weight: 500;
  }
  .proxy span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .proxy svg {
    flex: none;
  }
  .proxy:hover {
    background: var(--hover);
    color: var(--text);
  }
  .proxy.on {
    color: var(--success);
    border-color: #2c4a44;
  }
  .proxy.broken {
    color: var(--error);
    border-color: #5a3328;
  }

  .popover {
    position: absolute;
    top: calc(100% + 8px);
    left: 0;
    z-index: 20;
    width: 320px;
    box-sizing: border-box;
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    background: var(--chip);
    border: 1px solid var(--chip-border);
    border-radius: 12px;
    box-shadow: 0 14px 36px rgb(0 0 0 / 0.5);
  }
  form {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .full {
    margin: 0 0 6px;
    font-size: 13px;
    line-height: 1.45;
    color: var(--error);
  }
  label {
    font-size: 12px;
    color: var(--text-2);
  }
  input {
    height: 36px;
    box-sizing: border-box;
    padding: 0 12px;
    border-radius: 8px;
    border: 1px solid var(--chip-border);
    background: var(--bg);
    color: var(--text);
    font: inherit;
  }
  input:focus-visible {
    border-color: var(--accent);
    outline: none;
    box-shadow: 0 0 0 1px var(--accent);
  }
  .checkerr {
    margin: 0;
    font-size: 12px;
    line-height: 1.4;
    color: var(--error);
  }
  .primary {
    margin-top: 6px;
    align-self: flex-start;
    height: 36px;
    padding: 0 16px;
    border: 0;
    border-radius: 18px;
    background: var(--accent);
    color: var(--bg);
    font-weight: 600;
  }
  .primary:disabled {
    opacity: 0.55;
    cursor: default;
  }
</style>
