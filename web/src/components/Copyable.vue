<script setup lang="ts">
import { ref } from 'vue'
import { Copy } from '@lucide/vue'

const props = defineProps<{
  text: string
}>()

const copied = ref(false)

async function copy() {
  await navigator.clipboard.writeText(props.text)
  copied.value = true
  setTimeout(() => { copied.value = false }, 1500)
}
</script>

<template>
  <span class="copyable">
    <span class="copyable__text">{{ text }}</span>
    <button
      class="copyable__btn"
      :title="copied ? 'Copied!' : 'Copy'"
      :aria-label="copied ? 'Copied!' : 'Copy'"
      @click.stop="copy"
    >
      <Copy
        :size="13"
        :stroke-width="1.75"
      />
    </button>
  </span>
</template>

<style scoped>
.copyable {
  font-family: var(--font-mono);
  display: inline-flex;
  align-items: center;
  gap: 0;
}

.copyable__text {
  font-family: inherit;
}

.copyable__btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: none;
  border: none;
  padding: 0;
  margin-left: 6px;
  cursor: pointer;
  color: var(--fg-faint);
  line-height: 1;
}

.copyable__btn:hover {
  color: var(--primary);
}

.copyable__btn:focus-visible {
  outline: 2px solid var(--ring);
  border-radius: var(--radius-xs);
}
</style>
