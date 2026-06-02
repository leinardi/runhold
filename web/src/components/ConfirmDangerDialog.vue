<script setup lang="ts">
import { computed } from 'vue'
import { ShieldAlert, AlertTriangle } from '@lucide/vue'

const props = defineProps<{
  open: boolean
  title: string
  description: string
  confirmLabel?: string
  protected?: boolean
}>()

const emit = defineEmits<{
  confirm: []
  cancel: []
}>()

const isBlocked = computed(() => props.protected === true)
</script>

<template>
  <Teleport to="body">
    <Transition name="dialog">
      <div
        v-if="open"
        class="dialog-backdrop"
        role="presentation"
        @click.self="emit('cancel')"
      >
        <div
          class="dialog"
          role="alertdialog"
          :aria-modal="true"
          :aria-labelledby="'dialog-title'"
          :aria-describedby="'dialog-desc'"
        >
          <div class="dialog__header">
            <ShieldAlert
              v-if="isBlocked"
              class="dialog__icon dialog__icon--blocked"
              :size="20"
              :stroke-width="1.75"
              aria-hidden="true"
            />
            <AlertTriangle
              v-else
              class="dialog__icon dialog__icon--warn"
              :size="20"
              :stroke-width="1.75"
              aria-hidden="true"
            />
            <h2
              id="dialog-title"
              class="dialog__title"
            >
              {{ title }}
            </h2>
          </div>

          <p
            id="dialog-desc"
            class="dialog__description"
          >
            {{ description }}
          </p>

          <div
            v-if="isBlocked"
            class="dialog__block-notice"
          >
            <ShieldAlert
              :size="14"
              :stroke-width="2"
              aria-hidden="true"
            />
            This resource is protected by the <code>driftlock.protect=true</code> label and cannot be removed.
            Remove the label in your deployment definition first.
          </div>

          <p
            v-else
            class="dialog__iac-note"
          >
            DriftLock only modifies runtime state — your deployment definition remains unchanged.
          </p>

          <div class="dialog__actions">
            <button
              class="dialog__btn dialog__btn--cancel"
              @click="emit('cancel')"
            >
              Cancel
            </button>
            <button
              class="dialog__btn dialog__btn--confirm"
              :disabled="isBlocked"
              @click="!isBlocked && emit('confirm')"
            >
              {{ confirmLabel ?? 'Confirm' }}
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.dialog-backdrop {
  position: fixed;
  inset: 0;
  background: oklch(0 0 0 / 0.55);
  z-index: 80;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--space-4);
}

.dialog {
  background: var(--surface-1);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xl);
  padding: var(--space-6);
  width: 100%;
  max-width: 420px;
  box-shadow: var(--shadow-xl);
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.dialog__header {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}

.dialog__icon--warn {
  color: var(--warn);
  flex-shrink: 0;
}

.dialog__icon--blocked {
  color: var(--danger);
  flex-shrink: 0;
}

.dialog__title {
  font-size: var(--text-base);
  font-weight: 600;
  color: var(--fg);
  margin: 0;
}

.dialog__description {
  font-size: var(--text-sm);
  color: var(--fg-muted);
  margin: 0;
}

.dialog__block-notice {
  display: flex;
  align-items: flex-start;
  gap: var(--space-2);
  background: var(--danger-bg);
  border: 1px solid var(--danger-border);
  border-radius: var(--radius-md);
  padding: var(--space-3);
  font-size: var(--text-sm);
  color: var(--danger);
}

.dialog__iac-note {
  font-size: var(--text-xs);
  color: var(--fg-faint);
  margin: 0;
}

.dialog__actions {
  display: flex;
  gap: var(--space-3);
  justify-content: flex-end;
}

.dialog__btn {
  font-size: var(--text-sm);
  font-weight: 500;
  border-radius: var(--radius-md);
  padding: 8px 16px;
  cursor: pointer;
  border: 1px solid transparent;
  transition: background var(--dur-fast) var(--ease-out);
}

.dialog__btn--cancel {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg);
}

.dialog__btn--cancel:hover {
  background: var(--surface-2);
}

.dialog__btn--confirm {
  background: var(--danger);
  color: oklch(1 0 0);
}

.dialog__btn--confirm:hover:not(:disabled) {
  filter: brightness(1.1);
}

.dialog__btn--confirm:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.dialog-enter-active,
.dialog-leave-active {
  transition: opacity var(--dur-base) var(--ease-out);
}

.dialog-enter-from,
.dialog-leave-to {
  opacity: 0;
}
</style>
