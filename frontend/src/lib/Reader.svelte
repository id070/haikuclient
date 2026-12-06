<script lang="ts">
  import type { Message, MessageView } from './api'
  import { copyText } from './api'
  import { formatReaderDate } from './time'

  interface Props {
    message: Message | null
    view: MessageView | null
    loading: boolean
    error: string
    now: Date
    onShowImages: (always: boolean) => void
    onSave: (index: number) => void
    onOpenURL: (url: string) => void
  }
  let { message, view, loading, error, now, onShowImages, onSave, onOpenURL }: Props = $props()

  let always = $state(false)
  let frame = $state<HTMLIFrameElement>()
  let card = $state<HTMLDivElement>()

  // Right-click menu over the letter: copy a link (or the selected text)
  // without following it. Coordinates are in the main window.
  interface Menu {
    x: number
    y: number
    href: string
    text: string
  }
  let menu = $state<Menu | null>(null)
  let menuEl = $state<HTMLDivElement>()

  $effect(() => {
    // New letter: the checkbox starts unchecked again.
    void view?.ID
    always = false
    menu = null
  })

  $effect(() => {
    // Keep the menu inside the window and focus its first item.
    if (!menu || !menuEl) return
    const r = menuEl.getBoundingClientRect()
    const x = Math.max(4, Math.min(menu.x, window.innerWidth - r.width - 4))
    const y = Math.max(4, Math.min(menu.y, window.innerHeight - r.height - 4))
    menuEl.style.left = `${x}px`
    menuEl.style.top = `${y}px`
    menuEl.querySelector('button')?.focus()
  })

  function closeMenu() {
    menu = null
  }

  function isMailto(href: string): boolean {
    return /^mailto:/i.test(href)
  }

  // mailto:a@b.de?subject=x → a@b.de
  function mailAddress(href: string): string {
    const rest = href.replace(/^mailto:/i, '').split('?')[0]
    try {
      return decodeURIComponent(rest)
    } catch {
      return rest
    }
  }

  function copy(text: string) {
    closeMenu()
    copyText(text).catch(() => {})
  }

  function open(href: string) {
    closeMenu()
    onOpenURL(href)
  }

  function onMenuKey(e: KeyboardEvent) {
    if (!menuEl) return
    const items = Array.from(menuEl.querySelectorAll('button'))
    const i = items.indexOf(document.activeElement as HTMLButtonElement)
    if (e.key === 'Escape') {
      e.preventDefault()
      closeMenu()
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const step = e.key === 'ArrowDown' ? 1 : -1
      items[(i + step + items.length) % items.length]?.focus()
    } else if (e.key === 'Tab') {
      closeMenu()
    }
  }

  function onWindowPointer(e: PointerEvent) {
    if (menu && !menuEl?.contains(e.target as Node)) closeMenu()
  }

  function fit() {
    const body = frame?.contentDocument?.body
    if (!frame || !body) return
    frame.style.height = `${Math.max(body.scrollHeight, body.offsetHeight)}px`
  }

  function linkFrom(target: EventTarget | null): Element | null {
    const el = target as Element | null
    return typeof el?.closest === 'function' ? el.closest('a[href], area[href]') : null
  }

  function onLoad() {
    const doc = frame?.contentDocument
    if (!doc) return
    const follow = (e: MouseEvent) => {
      // auxclick also fires for the right button: only the left (click)
      // and middle buttons follow a link.
      if (e.type === 'auxclick' && e.button !== 1) return
      const a = linkFrom(e.target)
      if (!a) return
      e.preventDefault()
      const href = (a.getAttribute('href') ?? '').trim()
      if (href && !href.startsWith('#')) onOpenURL(href)
    }
    doc.addEventListener('click', follow)
    doc.addEventListener('auxclick', follow)
    doc.addEventListener('contextmenu', (e) => {
      e.preventDefault()
      const a = linkFrom(e.target)
      let href = (a?.getAttribute('href') ?? '').trim()
      if (href.startsWith('#')) href = ''
      const text = doc.getSelection()?.toString() ?? ''
      if (!href && !text.trim()) {
        closeMenu()
        return
      }
      const r = frame!.getBoundingClientRect()
      menu = { x: r.left + e.clientX, y: r.top + e.clientY, href, text }
    })
    doc.addEventListener('pointerdown', (e) => {
      if (e.button !== 2) closeMenu()
    })
    doc.addEventListener('scroll', closeMenu)
    doc.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') closeMenu()
    })
    for (const img of Array.from(doc.images)) {
      img.addEventListener('load', fit)
      img.addEventListener('error', fit)
    }
    fit()
  }

  $effect(() => {
    // Re-fit when the reader is resized (text rewraps).
    if (!card) return
    const ro = new ResizeObserver(() => fit())
    ro.observe(card)
    return () => ro.disconnect()
  })

  function size(n: number): string {
    if (n < 1024) return `${n} Б`
    if (n < 1024 * 1024) return `${Math.round(n / 1024)} КБ`
    return `${(n / 1024 / 1024).toFixed(1).replace('.', ',')} МБ`
  }
</script>

<svelte:window onpointerdown={onWindowPointer} onblur={closeMenu} onresize={closeMenu} />

<main class="reader" aria-label="Письмо">
  {#if view}
    <header>
      <span class="avatar" style:background={message?.Color ?? 'var(--text-3)'} aria-hidden="true">
        {message?.Initials ?? ''}
      </span>
      <div class="meta">
        <h2>{view.Subject}</h2>
        <div class="sub">
          <span title={view.FromAddr}>{view.FromName || view.FromAddr}</span>
          <span aria-hidden="true">→</span><span class="sr">кому</span>
          {view.AccountEmail} · {formatReaderDate(view.Date, now)}
        </div>
        {#if view.Attachments?.length}
          <ul class="atts" aria-label="Вложения">
            {#each view.Attachments as att (att.Index)}
              <li>
                <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
                  <path
                    d="M10.5 4.5 5.4 9.6a1.6 1.6 0 0 0 2.3 2.3l5.4-5.4a3 3 0 0 0-4.3-4.3L3.4 7.6a4.4 4.4 0 0 0 6.2 6.2l4-4"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="1.3"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
                <span class="fname">{att.Filename}</span>
                <span class="fsize">{size(att.Size)}</span>
                <button class="link" aria-label="Сохранить {att.Filename}" onclick={() => onSave(att.Index)}>
                  Сохранить
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
      {#if view.HasRemoteImages && !view.ImagesShown}
        <div class="images">
          <button class="link" onclick={() => onShowImages(always)}>Показать картинки</button>
          <label>
            <input type="checkbox" bind:checked={always} />
            Всегда для этого отправителя
          </label>
        </div>
      {/if}
    </header>
    <div class="body" onscroll={closeMenu}>
      <div class="card" bind:this={card}>
        <iframe
          bind:this={frame}
          title="Текст письма"
          sandbox="allow-same-origin"
          srcdoc={view.Doc}
          onload={onLoad}
        ></iframe>
      </div>
    </div>
    {#if menu}
      <div class="menu" role="menu" tabindex="-1" bind:this={menuEl} onkeydown={onMenuKey}>
        {#if menu.href}
          {#if isMailto(menu.href)}
            <button role="menuitem" onclick={() => copy(mailAddress(menu!.href))}>Копировать адрес</button>
          {:else}
            <button role="menuitem" onclick={() => copy(menu!.href)}>Копировать ссылку</button>
            <button role="menuitem" onclick={() => open(menu!.href)}>Открыть в браузере</button>
          {/if}
        {/if}
        {#if menu.text.trim()}
          <button role="menuitem" onclick={() => copy(menu!.text)}>Копировать текст</button>
        {/if}
      </div>
    {/if}
  {:else}
    <div class="placeholder">
      {#if error}
        <p class="error" role="alert">{error}</p>
      {:else if !loading}
        <p>Выберите письмо</p>
      {/if}
    </div>
  {/if}
</main>

<style>
  .reader {
    flex: 1 1 auto;
    min-width: 360px;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--panel);
  }
  header {
    flex: none;
    display: flex;
    gap: 14px;
    align-items: flex-start;
    padding: 18px 24px 14px;
    background: var(--bg);
    border-bottom: 1px solid var(--border);
  }
  .avatar {
    width: 40px;
    height: 40px;
    flex: none;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    font-weight: 700;
    color: var(--bg);
  }
  .meta {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  h2 {
    margin: 0;
    font-size: 18px;
    font-weight: 600;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .sub {
    font-size: 13px;
    color: var(--text-2);
    overflow-wrap: anywhere;
  }

  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-size: 13px;
    font-weight: 600;
    white-space: nowrap;
    border-radius: 2px;
  }
  .link:hover {
    color: #ffd08a;
  }

  .images {
    flex: none;
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 6px;
    padding-top: 2px;
  }
  .images label {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--text-2);
    cursor: pointer;
  }
  .images input {
    margin: 0;
    width: 14px;
    height: 14px;
    accent-color: var(--accent);
  }

  .atts {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin: 8px 0 0;
    padding: 0;
    list-style: none;
  }
  .atts li {
    height: 30px;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 12px 0 10px;
    border: 1px solid var(--chip-border);
    border-radius: 8px;
    background: var(--chip);
    color: var(--text-2);
    font-size: 13px;
  }
  .fname {
    color: var(--text);
    max-width: 260px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .fsize {
    font-size: 12px;
  }

  .body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 24px;
    display: flex;
    justify-content: center;
    align-items: flex-start;
  }
  .card {
    width: 100%;
    max-width: 640px;
    background: #fff;
    border-radius: 8px;
    overflow: hidden;
  }
  iframe {
    display: block;
    width: 100%;
    height: 120px;
    border: 0;
  }

  .menu {
    position: fixed;
    z-index: 50;
    min-width: 190px;
    padding: 4px;
    border: 1px solid var(--chip-border);
    border-radius: 8px;
    background: var(--chip);
    box-shadow: 0 8px 24px rgb(0 0 0 / 0.45);
    display: flex;
    flex-direction: column;
  }
  .menu button {
    all: unset;
    padding: 7px 10px;
    border-radius: 5px;
    font-size: 13px;
    color: var(--text);
    cursor: default;
  }
  .menu button:hover,
  .menu button:focus-visible {
    background: var(--selected);
  }
  .placeholder {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
    color: var(--text-2);
    text-align: center;
  }
  .error {
    color: var(--error);
  }
</style>
