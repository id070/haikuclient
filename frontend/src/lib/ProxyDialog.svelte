<script lang="ts">
  import { onMount, tick, untrack } from 'svelte'
  import { errorText, setProxy, type ProxySettings } from './api'
  import { parsePort } from './parseHint'
  import { DEFAULT_PORT, parseProxy, type ProxyType } from './proxyParse'

  interface Props {
    current: ProxySettings
    onClose: () => void
    onSaved: () => void
  }
  let { current, onClose, onSaved }: Props = $props()

  // The dialog edits a copy: later changes of `current` do not reset the form.
  const start = untrack(() => ({ ...current }))
  const initialType = (): ProxyType => (start.Type === 'http' || start.Type === 'socks5' ? start.Type : 'none')

  let dialog = $state<HTMLDialogElement>()
  let hostInput = $state<HTMLInputElement>()
  let type = $state<ProxyType>(initialType())
  let host = $state(start.Host)
  let port = $state(start.Port ? String(start.Port) : '')
  let username = $state(start.Username)
  let password = $state('')
  // A saved password is kept while this is true and the field stays empty.
  let keepPassword = $state(start.HasPassword)
  let busy = $state(false)
  let error = $state('')

  const portNum = $derived(port.trim() === '' && type !== 'none' ? DEFAULT_PORT[type] : parsePort(port))
  const ready = $derived(type === 'none' || (host.trim() !== '' && portNum !== null))

  const TYPES: [ProxyType, string][] = [
    ['none', 'Без прокси'],
    ['http', 'HTTP'],
    ['socks5', 'SOCKS5'],
  ]

  async function selectType(t: ProxyType) {
    type = t
    error = ''
    if (t !== 'none') {
      await tick()
      hostInput?.focus()
    }
  }

  function onTypeKey(e: KeyboardEvent) {
    const i = TYPES.findIndex(([t]) => t === type)
    let n = i
    if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') n = (i + TYPES.length - 1) % TYPES.length
    else if (e.key === 'ArrowRight' || e.key === 'ArrowDown') n = (i + 1) % TYPES.length
    else return
    e.preventDefault()
    type = TYPES[n][0]
    error = ''
    document.getElementById(`proxy-type-${type}`)?.focus()
  }

  // A whole proxy pasted into the host field is split into the fields.
  function onHostInput() {
    error = ''
    const p = parseProxy(host)
    if (!p) return
    if (p.type) type = p.type
    host = p.host
    if (p.port !== undefined) port = String(p.port)
    if (p.username !== undefined) {
      username = p.username
      password = p.password ?? ''
      keepPassword = false
    }
  }

  function onPasswordInput() {
    error = ''
    if (password !== '') keepPassword = false
  }

  function onUsernameInput() {
    error = ''
    if (username.trim() === '') keepPassword = false
  }

  async function save(e: SubmitEvent) {
    e.preventDefault()
    if (!ready || busy) return
    busy = true
    error = ''
    try {
      await setProxy({
        Type: type,
        Host: host.trim(),
        Port: portNum ?? 0,
        Username: username.trim(),
        Password: password,
        HasPassword: keepPassword,
        Broken: false,
      })
      onSaved()
      close()
    } catch (err) {
      error = errorText(err)
    } finally {
      busy = false
    }
  }

  let closed = false
  function close() {
    if (closed) return
    closed = true
    onClose()
  }

  function onCancel(e: Event) {
    e.preventDefault()
    close()
  }

  onMount(async () => {
    dialog?.showModal()
    await tick()
    if (type === 'none') document.getElementById(`proxy-type-${type}`)?.focus()
    else hostInput?.focus()
  })
</script>

<dialog bind:this={dialog} aria-labelledby="proxy-title" aria-describedby="proxy-intro" oncancel={onCancel}>
  <header>
    <h2 id="proxy-title">Прокси</h2>
    <button class="icon" aria-label="Закрыть" onclick={close}>
      <svg width="12" height="12" viewBox="0 0 10 10" aria-hidden="true">
        <path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
      </svg>
    </button>
  </header>

  <form onsubmit={save}>
    <p class="intro" id="proxy-intro">
      С прокси программа выходит в сеть только через него: почтовые серверы, определение сервера и
      картинки в письмах. Ссылки из писем открываются в браузере с его собственными настройками.
    </p>

    {#if start.Broken}
      <p class="warn" role="alert">
        Сохранённые настройки прокси не читаются, поэтому все подключения остановлены. Укажите прокси заново.
      </p>
    {/if}

    <div class="types" role="radiogroup" aria-label="Тип прокси">
      {#each TYPES as [t, label] (t)}
        <button
          type="button"
          id="proxy-type-{t}"
          role="radio"
          aria-checked={type === t}
          tabindex={type === t ? 0 : -1}
          onclick={() => selectType(t)}
          onkeydown={onTypeKey}
        >
          {label}
        </button>
      {/each}
    </div>

    {#if type !== 'none'}
      <div class="grid">
        <div class="field host">
          <label for="proxy-host">Адрес</label>
          <input
            id="proxy-host"
            bind:this={hostInput}
            bind:value={host}
            oninput={onHostInput}
            placeholder="proxy.example.com или socks5://логин:пароль@хост:порт"
            autocomplete="off"
            spellcheck="false"
          />
        </div>
        <div class="field">
          <label for="proxy-port">Порт</label>
          <input
            id="proxy-port"
            bind:value={port}
            oninput={() => (error = '')}
            inputmode="numeric"
            placeholder={String(DEFAULT_PORT[type])}
            aria-invalid={portNum === null}
            autocomplete="off"
          />
        </div>
      </div>
      <div class="grid pair">
        <div class="field">
          <label for="proxy-user">Логин <span class="opt">— если нужен</span></label>
          <input
            id="proxy-user"
            bind:value={username}
            oninput={onUsernameInput}
            autocomplete="off"
            spellcheck="false"
          />
        </div>
        <div class="field">
          <label for="proxy-pass">Пароль</label>
          <input
            id="proxy-pass"
            type="password"
            bind:value={password}
            oninput={onPasswordInput}
            placeholder={keepPassword ? 'сохранён' : ''}
            disabled={username.trim() === ''}
            autocomplete="new-password"
          />
        </div>
      </div>
    {/if}

    {#if error}
      <p class="err" role="alert">{error}</p>
    {/if}

    <footer>
      <button type="button" class="ghost" onclick={close}>Отмена</button>
      <button type="submit" class="primary" disabled={!ready || busy} aria-busy={busy}>
        {busy ? (type === 'none' ? 'Сохраняю…' : 'Проверяю…') : 'Сохранить'}
      </button>
    </footer>
  </form>
</dialog>

<style>
  dialog {
    width: 520px;
    max-width: calc(100vw - 48px);
    box-sizing: border-box;
    padding: 0;
    border: 1px solid var(--chip-border);
    border-radius: 14px;
    background: var(--chip);
    color: var(--text);
    box-shadow: 0 24px 60px rgb(0 0 0 / 0.5);
  }
  dialog::backdrop {
    background: rgb(8 9 10 / 0.72);
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 20px 24px 0;
  }
  h2 {
    margin: 0;
    font-size: 18px;
    font-weight: 600;
  }
  .icon {
    width: 32px;
    height: 32px;
    margin-right: -8px;
    padding: 0;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--text-2);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .icon:hover {
    background: var(--selected);
    color: var(--text);
  }
  form {
    padding: 12px 24px 20px;
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  .intro {
    margin: 0;
    font-size: 13px;
    line-height: 1.5;
    color: var(--text-2);
  }
  .warn,
  .err {
    margin: 0;
    font-size: 13px;
    line-height: 1.45;
    color: var(--error);
  }
  .types {
    display: flex;
    gap: 4px;
    padding: 4px;
    align-self: flex-start;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--panel);
  }
  [role='radio'] {
    height: 32px;
    padding: 0 14px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--text-2);
    font-weight: 500;
  }
  [role='radio']:hover {
    color: var(--text);
  }
  [role='radio'][aria-checked='true'] {
    background: var(--selected);
    color: #f4f2ee;
    font-weight: 600;
  }
  .grid {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 96px;
    gap: 12px;
  }
  .grid.pair {
    grid-template-columns: 1fr 1fr;
  }
  .field {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  label {
    font-size: 13px;
    color: var(--text-2);
  }
  .opt {
    color: var(--text-3);
  }
  input {
    width: 100%;
    height: 40px;
    box-sizing: border-box;
    padding: 0 12px;
    border: 1px solid var(--field-border);
    border-radius: 8px;
    background: var(--panel);
    color: var(--text);
  }
  input::placeholder {
    color: #6b6f76;
  }
  input:disabled {
    opacity: 0.5;
  }
  input:focus-visible {
    outline: none;
    border-color: var(--accent);
    box-shadow: 0 0 0 1px var(--accent);
  }
  input[aria-invalid='true'] {
    border-color: var(--error);
  }
  footer {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 4px;
  }
  footer button {
    height: 36px;
    padding: 0 16px;
    border-radius: 18px;
    font-weight: 600;
  }
  .ghost {
    border: 1px solid #3a3e45;
    background: transparent;
    color: var(--text);
  }
  .ghost:hover {
    background: var(--hover);
  }
  .primary {
    border: 0;
    background: var(--accent);
    color: var(--bg);
  }
  .primary:disabled {
    opacity: 0.55;
    cursor: default;
  }
</style>
