<script lang="ts">
  interface Props {
    onAdd: () => void
  }
  let { onAdd }: Props = $props()
</script>

<section class="empty" aria-labelledby="empty-title">
  <svg width="48" height="48" viewBox="0 0 48 48" aria-hidden="true">
    <path
      d="M8 26v12a2 2 0 0 0 2 2h28a2 2 0 0 0 2-2V26M8 26l5.5-15A2 2 0 0 1 15.4 9.7h17.2a2 2 0 0 1 1.9 1.3L40 26M8 26h9l2.5 5h9l2.5-5h9"
      fill="none"
      stroke="currentColor"
      stroke-width="1.6"
      stroke-linejoin="round"
      stroke-linecap="round"
    />
  </svg>
  <h1 id="empty-title">Добавьте первый ящик</h1>
  <button onclick={onAdd}>Добавить ящики</button>
</section>

<style>
  .empty {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 14px;
    padding: 24px;
    background: var(--bg);
    color: var(--text-2);
  }
  h1 {
    margin: 4px 0 6px;
    font-size: 20px;
    font-weight: 600;
    color: var(--text);
  }
  button {
    height: 40px;
    padding: 0 20px;
    border: 0;
    border-radius: 20px;
    background: var(--accent);
    color: var(--bg);
    font-weight: 600;
  }
  button:hover {
    background: #f4c172;
  }
</style>
