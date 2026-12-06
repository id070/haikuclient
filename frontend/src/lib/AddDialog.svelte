<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { addChecked, checkBatch, checkOne, errorText, onBatchRow, type CheckRow, type ManualServer } from './api'
  import { addLabel, maskParts, parsePort, removeLines, rowMatchesLine } from './parseHint'

  interface Props {
    onClose: () => void
  }
  let { onClose }: Props = $props()

  type Tab = 'one' | 'list'
  const TAB_KEY = 'haikuclient.addTab'

  function savedTab(): Tab {
    try {
      return localStorage.getItem(TAB_KEY) === 'one' ? 'one' : 'list'
    } catch {
      return 'list'
    }
  }

  let dialog = $state<HTMLDialogElement>()
  let tab = $state<Tab>(savedTab())
  let closed = false

  function close() {
    if (closed) return
    closed = true
    // Checks still running keep going in the backend; their results are
    // dropped with this component and their tokens expire unused.
    onClose()
  }

  function selectTab(t: Tab) {
    tab = t
    try {
      localStorage.setItem(TAB_KEY, t)
    } catch {
      // storage unavailable: the tab is just not remembered
    }
  }

  function onTabKey(e: KeyboardEvent) {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight' && e.key !== 'Home' && e.key !== 'End') return
    e.preventDefault()
    const next: Tab = e.key === 'Home' ? 'one' : e.key === 'End' ? 'list' : tab === 'one' ? 'list' : 'one'
    selectTab(next)
    document.getElementById(`add-tab-${next}`)?.focus()
  }

  // ---- Один ящик ----------------------------------------------------------

  let email = $state('')
  let password = $state('')
  let manualOpen = $state(false)
  let host = $state('')
  let port = $state('993')
  let security = $state<'tls' | 'starttls'>('tls')
  let username = $state('')
  let oneBusy = $state(false)
  let oneRow = $state<CheckRow | null>(null)
  let oneError = $state('')
  let emailInput = $state<HTMLInputElement>()

  const portNum = $derived(parsePort(port))
  const oneReady = $derived(
    email.trim() !== '' && password !== '' && (!manualOpen || (host.trim() !== '' && portNum !== null)),
  )

  function onOneInput() {
    // A shown result belongs to the values that were checked.
    if (!oneBusy) {
      oneRow = null
      oneError = ''
    }
  }

  function onSecurity() {
    // Follow the standard port unless the user typed another one.
    if (security === 'starttls' && port === '993') port = '143'
    if (security === 'tls' && port === '143') port = '993'
  }

  function pendingRow(addr: string): CheckRow {
    return { Line: 0, Email: addr, Status: 'checking', Server: '', Message: '', Count: 0, Token: '' } as CheckRow
  }

  async function submitOne(e: SubmitEvent) {
    e.preventDefault()
    if (oneBusy || !oneReady) return
    const addr = email.trim()
    const manual: ManualServer | null = manualOpen
      ? ({ Host: host.trim(), Port: portNum ?? 0, Security: security, Username: username.trim() || addr } as ManualServer)
      : null
    oneBusy = true
    oneError = ''
    oneRow = pendingRow(addr)
    try {
      const row = await checkOne(addr, password, manual)
      if (closed) return
      oneRow = row
      if (row.Status !== 'ok' || !row.Token) return
      const n = await addChecked([row.Token])
      if (n > 0) {
        close()
        return
      }
      oneRow = { ...row, Status: 'error', Message: 'Не удалось добавить ящик. Проверьте ещё раз', Token: '' } as CheckRow
    } catch (err) {
      oneRow = null
      oneError = errorText(err)
    } finally {
      oneBusy = false
    }
  }

  // ---- Списком ------------------------------------------------------------

  let text = $state('')
  let rows = $state<CheckRow[]>([])
  let running = $state(false)
  let stale = false // the text changed while a check was running
  let checkedText = '' // the text the current rows belong to
  // Maps a line number of the running check to the current text (0 = line
  // was added and removed). Changes when boxes are added mid-check.
  let lineMap = (n: number) => n
  let adding = $state(false)
  let listNotice = $state('')
  let area = $state<HTMLTextAreaElement>()
  let scrollX = $state(0)
  let scrollY = $state(0)

  const lineCount = $derived(text.split('\n').length)
  const visibleLines = $derived(Math.min(8, Math.max(5, lineCount)))
  const masked = $derived(text.split('\n').map(maskParts))
  const sortedRows = $derived([...rows].sort((a, b) => a.Line - b.Line))
  const okRows = $derived(rows.filter((r) => r.Status === 'ok' && r.Token))

  // A row of the running check, mapped to the current text; null if it does
  // not belong there (removed after adding, or an event of an earlier check
  // that was cancelled by closing the dialog: events carry no batch id).
  function mapRunRow(row: CheckRow): CheckRow | null {
    const line = lineMap(row.Line)
    if (line < 1 || !rowMatchesLine(checkedText, line, row.Email)) return null
    return line === row.Line ? row : ({ ...row, Line: line } as CheckRow)
  }

  function onRunRow(row: CheckRow) {
    const r = mapRunRow(row)
    if (r) upsert(r)
  }

  function upsert(row: CheckRow) {
    const i = rows.findIndex((r) => r.Line === row.Line)
    if (i < 0) rows.push(row)
    else if (!(row.Status === 'checking' && rows[i].Status !== 'checking')) rows[i] = row
  }

  async function runCheck() {
    if (running || adding || text.trim() === '') return
    running = true
    stale = false
    rows = []
    listNotice = ''
    checkedText = text
    lineMap = (n) => n
    try {
      const final = await checkBatch(text)
      if (!stale && !closed) {
        // The final answer is authoritative: exactly this run's lines.
        const mapped = (final ?? []).map(mapRunRow).filter((r): r is CheckRow => r !== null)
        rows = [...new Map(mapped.map((r) => [r.Line, r])).values()]
      }
    } catch (err) {
      if (!stale) listNotice = errorText(err)
    } finally {
      running = false
    }
  }

  function onListInput() {
    // Results no longer map to the lines once the text changes.
    if (running) stale = true
    if (rows.length > 0) rows = []
    listNotice = ''
  }

  function onListKey(e: KeyboardEvent) {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
      e.preventDefault()
      if (rows.length === 0) runCheck()
    }
  }

  $effect(() => {
    // The textarea is re-created when the list tab is shown again; it starts
    // unscrolled, so the mirror must too.
    if (area) syncScroll()
  })

  function syncScroll() {
    if (!area) return
    scrollX = area.scrollLeft
    scrollY = area.scrollTop
  }

  async function addAll() {
    const ok = okRows
    if (adding || ok.length === 0) return
    adding = true
    listNotice = ''
    try {
      const n = await addChecked(ok.map((r) => r.Token))
      if (closed) return
      if (n !== ok.length) {
        // Some tokens expired; which ones is unknown, so check everything again.
        if (running) stale = true
        rows = []
        listNotice = `Добавлено ${n} из ${ok.length}. Проверьте список ещё раз`
        return
      }
      const done = new Set(ok.map((r) => r.Line))
      const rest = removeLines(checkedText, done)
      if (rest.text.trim() === '') {
        close()
        return
      }
      text = rest.text
      checkedText = rest.text
      const prev = lineMap
      lineMap = (n) => {
        const m = prev(n)
        return m > 0 ? rest.renumber(m) : 0
      }
      rows = rows.filter((r) => !done.has(r.Line)).map((r) => ({ ...r, Line: rest.renumber(r.Line) }) as CheckRow)
      await tick()
      syncScroll()
    } catch (err) {
      listNotice = errorText(err)
    } finally {
      adding = false
    }
  }

  // ---- lifecycle ----------------------------------------------------------

  async function focusFirst() {
    await tick()
    if (tab === 'one') emailInput?.focus()
    else area?.focus()
  }

  onMount(() => {
    const off = onBatchRow((row) => {
      if (running && !stale && !closed) onRunRow(row)
    })
    dialog?.showModal()
    focusFirst()
    return off
  })

  function onCancel(e: Event) {
    // Esc: close even while a check is running.
    e.preventDefault()
    close()
  }

  const BADGE_LABEL: Record<string, string> = {
    checking: 'проверяется',
    ok: 'готов',
    warn: 'внимание',
    error: 'ошибка',
  }
</script>

{#snippet badge(status: string)}
  <span class="badge {status}" role="img" aria-label={BADGE_LABEL[status] ?? status}>
    <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
      {#if status === 'ok'}
        <path d="M3 6.3l2.1 2.1L9.2 4" />
      {:else if status === 'warn'}
        <path d="M6 3v3.4M6 8.9v0" />
      {:else if status === 'error'}
        <path d="M3.9 3.9l4.2 4.2M8.1 3.9L3.9 8.1" />
      {:else}
        <path d="M3 6.2v0M6 6.2v0M9 6.2v0" />
      {/if}
    </svg>
  </span>
{/snippet}

{#snippet resultRow(r: CheckRow)}
  <li class="row">
    {@render badge(r.Status)}
    <div class="what">
      <span class="addr">{r.Email}</span>
      <span class="msg {r.Status}">{r.Message || (r.Status === 'checking' ? 'Определяю сервер…' : '')}</span>
    </div>
    <span class="server">{r.Server}</span>
  </li>
{/snippet}

<dialog bind:this={dialog} aria-labelledby="add-title" oncancel={onCancel}>
  <header>
    <h2 id="add-title">Добавить ящики</h2>
    <button class="icon" aria-label="Закрыть" onclick={close}>
      <svg width="12" height="12" viewBox="0 0 10 10" aria-hidden="true">
        <path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
      </svg>
    </button>
  </header>

  <div class="tabs" role="tablist" aria-label="Способ добавления">
    {#each [['one', 'Один ящик'], ['list', 'Списком']] as [id, label] (id)}
      <button
        id="add-tab-{id}"
        role="tab"
        aria-selected={tab === id}
        aria-controls="add-panel-{id}"
        tabindex={tab === id ? 0 : -1}
        onclick={() => selectTab(id as Tab)}
        onkeydown={onTabKey}
      >
        {label}
      </button>
    {/each}
  </div>

  {#if tab === 'one'}
    <div class="panel" id="add-panel-one" role="tabpanel" aria-labelledby="add-tab-one">
      <form id="add-one" class="one" onsubmit={submitOne}>
        <div class="pair">
          <div class="field">
            <label for="add-email">Адрес</label>
            <input
              id="add-email"
              inputmode="email"
              autocomplete="off"
              spellcheck="false"
              bind:value={email}
              bind:this={emailInput}
              oninput={onOneInput}
            />
          </div>
          <div class="field">
            <label for="add-password">Пароль</label>
            <input id="add-password" type="password" autocomplete="new-password" bind:value={password} oninput={onOneInput} />
          </div>
        </div>

        <button
          type="button"
          class="disclose"
          aria-expanded={manualOpen}
          aria-controls="add-manual"
          onclick={() => (manualOpen = !manualOpen)}
        >
          <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
            <path d="M3.5 2l3 3-3 3" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          Настроить вручную
        </button>

        {#if manualOpen}
          <div class="manual" id="add-manual">
            <div class="field host">
              <label for="add-host">Сервер</label>
              <input id="add-host" class="mono-ish" autocomplete="off" spellcheck="false" placeholder="imap.example.de" bind:value={host} />
            </div>
            <div class="field port">
              <label for="add-port">Порт</label>
              <input
                id="add-port"
                class="mono-ish"
                inputmode="numeric"
                autocomplete="off"
                aria-invalid={portNum === null}
                aria-describedby={portNum === null ? 'add-port-err' : undefined}
                bind:value={port}
              />
            </div>
            <div class="field sec">
              <label for="add-sec">Шифрование</label>
              <div class="select">
                <select id="add-sec" bind:value={security} onchange={onSecurity}>
                  <option value="tls">SSL/TLS</option>
                  <option value="starttls">STARTTLS</option>
                </select>
                <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
                  <path d="M2 3.5l3 3 3-3" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </div>
            </div>
            {#if portNum === null}
              <p class="field-err" id="add-port-err">Порт: число от 1 до 65535</p>
            {/if}
            <div class="field login">
              <label for="add-login">Логин</label>
              <input
                id="add-login"
                class="mono-ish"
                autocomplete="off"
                spellcheck="false"
                placeholder={email.trim() || 'как адрес'}
                bind:value={username}
              />
            </div>
          </div>
        {/if}
      </form>

      {#if oneRow}
        <ul class="results" aria-live="polite">
          {@render resultRow(oneRow)}
        </ul>
      {:else if oneError}
        <p class="notice" role="alert">{oneError}</p>
      {/if}
    </div>
  {:else}
    <div class="panel list" id="add-panel-list" role="tabpanel" aria-labelledby="add-tab-list">
      <div class="intro">
        <div class="hint">
          <label for="add-list">По одной строке: <span class="mono">адрес:пароль</span>. Сервер и порт определятся сами.</label>
          {#if rows.length > 0 && !running && !adding}
            <button class="again" onclick={runCheck} disabled={adding}>
              <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
                <path
                  d="M9.6 4.6A4 4 0 1 0 10 7M9.8 2.2v2.6H7.2"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.3"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
              </svg>
              Проверить снова
            </button>
          {/if}
        </div>
        <div class="editor" style:--lines={visibleLines}>
          <div class="mirror" aria-hidden="true">
            <div class="mirror-text" style:transform="translate({-scrollX}px, {-scrollY}px)">{#each masked as [shown, hidden], i}{shown}<span class="masked">{hidden}</span>{i < masked.length - 1 ? '\n' : ''}{/each}&#8203;</div>
          </div>
          <textarea
            id="add-list"
            wrap="off"
            spellcheck="false"
            autocomplete="off"
            autocapitalize="off"
            placeholder={'anna@web.de:пароль\nmax@gmx.de:пароль'}
            readonly={adding}
            bind:value={text}
            bind:this={area}
            oninput={onListInput}
            onkeydown={onListKey}
            onscroll={syncScroll}
          ></textarea>
        </div>
      </div>

      {#if sortedRows.length > 0}
        <ul class="results scroll" aria-label="Результаты проверки">
          {#each sortedRows as r (r.Line)}
            {@render resultRow(r)}
          {/each}
        </ul>
      {/if}
    </div>
  {/if}

  <footer>
    {#if tab === 'list' && listNotice}
      <span class="status err" role="alert">{listNotice}</span>
    {:else if tab === 'list' && rows.length > 0}
      <span class="status" aria-live="polite">
        Готово {okRows.length} из {rows.length} · ящики с ошибкой не добавятся, строку можно исправить
      </span>
    {:else}
      <span></span>
    {/if}
    <div class="actions">
      <button class="ghost" onclick={close}>Отмена</button>
      {#if tab === 'one'}
        <button class="primary" type="submit" form="add-one" aria-disabled={!oneReady || oneBusy} aria-busy={oneBusy}>
          Добавить
        </button>
      {:else}
        <!-- One element for both steps, and aria-disabled instead of disabled,
             so focus stays on it after «Проверить» (handlers check the state). -->
        <button
          class="primary"
          onclick={rows.length === 0 ? runCheck : addAll}
          aria-disabled={rows.length === 0 ? running || text.trim() === '' : okRows.length === 0 || adding}
          aria-busy={rows.length === 0 ? running : adding}
        >
          {rows.length === 0 ? 'Проверить' : addLabel(okRows.length)}
        </button>
      {/if}
    </div>
  </footer>
</dialog>

<style>
  dialog {
    width: 720px;
    max-width: calc(100vw - 48px);
    max-height: calc(100vh - 48px);
    box-sizing: border-box;
    padding: 0;
    border: 1px solid var(--chip-border);
    border-radius: 14px;
    background: var(--chip);
    color: var(--text);
    box-shadow: 0 24px 60px rgb(0 0 0 / 0.5);
  }
  dialog[open] {
    display: flex;
    flex-direction: column;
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

  .tabs {
    display: flex;
    gap: 4px;
    padding: 14px 24px 0;
  }
  [role='tab'] {
    height: 36px;
    padding: 0 14px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--text-2);
    font-weight: 500;
  }
  [role='tab']:hover {
    color: var(--text);
  }
  [role='tab'][aria-selected='true'] {
    background: var(--selected);
    color: #f4f2ee;
    font-weight: 600;
  }

  .panel {
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .panel.list {
    flex: 1 1 auto;
  }

  /* shared field styles */
  label {
    font-size: 13px;
    color: var(--text-2);
  }
  input,
  select {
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
  input:focus-visible,
  select:focus-visible {
    outline: none;
    border-color: var(--accent);
    box-shadow: 0 0 0 1px var(--accent);
  }
  .mono-ish {
    font-family: var(--mono);
    font-size: 12.5px;
  }

  /* Один ящик */
  .one {
    padding: 18px 24px 16px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .pair {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 12px;
  }
  .field {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .disclose {
    align-self: flex-start;
    height: 28px;
    margin: -2px 0 0 -6px;
    padding: 0 8px 0 6px;
    display: flex;
    align-items: center;
    gap: 6px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--text-2);
    font-size: 13px;
  }
  .disclose:hover {
    color: var(--text);
  }
  .disclose svg {
    transition: transform 120ms ease;
  }
  .disclose[aria-expanded='true'] svg {
    transform: rotate(90deg);
  }
  .manual {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 92px 148px;
    gap: 12px;
    padding: 14px;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: rgb(17 19 21 / 0.5);
  }
  .manual .login,
  .field-err {
    grid-column: 1 / -1;
  }
  .field-err {
    margin: -4px 0 0;
    font-size: 12.5px;
    color: var(--error);
  }
  input[aria-invalid='true'] {
    border-color: var(--error);
  }
  .select {
    position: relative;
    color: var(--text-2);
  }
  select {
    appearance: none;
    padding-right: 30px;
    cursor: pointer;
  }
  .select svg {
    position: absolute;
    right: 12px;
    top: 15px;
    pointer-events: none;
  }
  .notice {
    margin: 0;
    padding: 0 24px 16px;
    font-size: 12.5px;
    color: var(--error);
  }

  /* Списком */
  .intro {
    padding: 16px 24px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .hint {
    min-height: 24px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  .mono {
    font-family: var(--mono);
    font-size: 12.5px;
    color: var(--text);
  }
  .again {
    flex: none;
    height: 26px;
    margin-right: -8px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    gap: 6px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--accent);
    font-size: 13px;
    font-weight: 500;
  }
  .again:hover {
    background: var(--selected);
  }
  .again:disabled {
    opacity: 0.5;
    cursor: default;
  }

  /*
   * Masked editor: the textarea keeps the real text (transparent, native caret
   * and selection) above a mirror that draws the same lines with the password
   * replaced by dots. Both share font, size, line-height and padding; wrapping
   * is off so a line can never break differently in the two layers, and the
   * mirror follows the textarea's scroll offsets.
   */
  .editor {
    position: relative;
    height: calc(var(--lines) * 21.875px + 20px);
    border: 1px solid var(--field-border);
    border-radius: 8px;
    background: var(--panel);
    overflow: hidden;
  }
  .editor:focus-within {
    border-color: var(--accent);
    box-shadow: 0 0 0 1px var(--accent);
  }
  .mirror,
  textarea {
    position: absolute;
    inset: 0;
    box-sizing: border-box;
    margin: 0;
    padding: 10px 12px;
    border: 0;
    font-family: var(--mono);
    font-size: 12.5px;
    font-weight: 400;
    line-height: 1.75;
    letter-spacing: 0;
    tab-size: 4;
    white-space: pre;
  }
  .mirror {
    overflow: hidden;
    color: #c9c6c0;
    pointer-events: none;
  }
  .mirror-text {
    will-change: transform;
  }
  .masked {
    color: #6b6f76;
  }
  textarea {
    width: 100%;
    height: 100%;
    resize: none;
    overflow: auto;
    background: transparent;
    color: transparent;
    caret-color: var(--text);
    outline: none;
    scrollbar-width: thin;
    scrollbar-color: #3a3e45 transparent;
  }
  textarea::placeholder {
    color: #6b6f76;
  }
  textarea::selection {
    color: transparent;
    background: rgb(240 179 87 / 0.3);
  }

  /* result rows (both tabs) */
  .results {
    margin: 0;
    padding: 0 24px;
    list-style: none;
  }
  .results.scroll {
    flex: 1 1 auto;
    min-height: 0;
    overflow-y: auto;
    scrollbar-width: thin;
    scrollbar-color: #3a3e45 transparent;
  }
  .row {
    display: grid;
    grid-template-columns: 22px minmax(0, 1fr) auto;
    gap: 2px 10px;
    padding: 10px 0;
    border-top: 1px solid var(--border);
    align-items: start;
  }
  .badge {
    width: 20px;
    height: 20px;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    background: var(--text-2);
  }
  .badge svg {
    fill: none;
    stroke: var(--bg);
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .badge.ok {
    background: var(--success);
  }
  .badge.warn {
    background: var(--accent);
  }
  .badge.error {
    background: var(--error);
  }
  .badge.checking {
    animation: pulse 1.4s ease-in-out infinite;
  }
  @keyframes pulse {
    50% {
      opacity: 0.45;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .badge.checking {
      animation: none;
    }
  }
  .what {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .addr {
    font-weight: 500;
    overflow-wrap: anywhere;
  }
  .msg {
    font-size: 12.5px;
    line-height: 1.45;
    color: var(--text-2);
  }
  .msg.warn {
    color: var(--accent);
  }
  .msg.error {
    color: var(--error);
  }
  .server {
    padding-top: 2px;
    font-family: var(--mono);
    font-size: 11.5px;
    color: var(--text-3);
    white-space: nowrap;
  }

  footer {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-top: 4px;
    padding: 16px 24px 20px;
    border-top: 1px solid var(--border);
  }
  .status {
    font-size: 12.5px;
    line-height: 1.4;
    color: var(--text-2);
  }
  .status.err {
    color: var(--error);
  }
  .actions {
    flex: none;
    display: flex;
    gap: 8px;
  }
  .actions button {
    height: 40px;
    padding: 0 16px;
    border-radius: 8px;
    white-space: nowrap;
  }
  .ghost {
    border: 1px solid #3a3e45;
    background: transparent;
    color: var(--text);
  }
  .ghost:hover {
    background: var(--selected);
  }
  .primary {
    border: 0;
    background: var(--accent);
    color: var(--bg);
    font-weight: 600;
  }
  .primary:hover:not([aria-disabled='true']) {
    background: #f4c172;
  }
  .primary[aria-disabled='true'] {
    background: var(--selected);
    color: var(--text-3);
    cursor: default;
  }
</style>
