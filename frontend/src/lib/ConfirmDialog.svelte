<script lang="ts">
  interface Props {
    open: boolean
    title: string
    text: string
    confirmLabel: string
    cancelLabel?: string
    onConfirm: () => void
    onCancel: () => void
  }
  let { open, title, text, confirmLabel, cancelLabel = 'Отмена', onConfirm, onCancel }: Props = $props()

  let dialog = $state<HTMLDialogElement>()
  let cancelBtn = $state<HTMLButtonElement>()

  $effect(() => {
    if (!dialog) return
    if (open && !dialog.open) {
      dialog.showModal()
      cancelBtn?.focus()
    } else if (!open && dialog.open) {
      dialog.close()
    }
  })

  function onClose() {
    // Esc or any other close that did not come from the buttons.
    if (open) onCancel()
  }
</script>

<dialog bind:this={dialog} aria-labelledby="confirm-title" aria-describedby="confirm-text" onclose={onClose}>
  <h2 id="confirm-title">{title}</h2>
  <p id="confirm-text">{text}</p>
  <div class="actions">
    <button class="ghost" bind:this={cancelBtn} onclick={onCancel}>{cancelLabel}</button>
    <button class="danger" onclick={onConfirm}>{confirmLabel}</button>
  </div>
</dialog>

<style>
  dialog {
    width: 400px;
    max-width: calc(100vw - 48px);
    box-sizing: border-box;
    padding: 22px 24px 18px;
    border: 1px solid var(--chip-border);
    border-radius: 14px;
    background: var(--chip);
    color: var(--text);
    box-shadow: 0 20px 48px rgb(0 0 0 / 0.55);
  }
  dialog::backdrop {
    background: rgb(8 9 10 / 0.6);
  }
  h2 {
    margin: 0 0 8px;
    font-size: 16px;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  p {
    margin: 0;
    font-size: 13.5px;
    line-height: 1.5;
    color: var(--text-2);
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 20px;
  }
  button {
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
  .danger {
    border: 0;
    background: var(--error);
    color: var(--bg);
  }
  .danger:hover {
    background: #f4a084;
  }
</style>
