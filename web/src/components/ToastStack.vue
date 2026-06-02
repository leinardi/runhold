<script setup lang="ts">
import { CheckCircle, XCircle, X } from '@lucide/vue'
import { useToast } from '@/composables/useToast'

const { toasts, remove } = useToast()
</script>

<template>
  <Teleport to="body">
    <div
      class="toast-stack"
      aria-live="polite"
      aria-label="Notifications"
    >
      <TransitionGroup name="toast">
        <div
          v-for="toast in toasts"
          :key="toast.id"
          class="toast"
          :class="`toast--${toast.variant}`"
          role="status"
        >
          <CheckCircle
            v-if="toast.variant === 'success'"
            :size="16"
            :stroke-width="2"
            aria-hidden="true"
          />
          <XCircle
            v-else
            :size="16"
            :stroke-width="2"
            aria-hidden="true"
          />

          <span class="toast__message">{{ toast.message }}</span>

          <RouterLink
            v-if="toast.actionLabel && toast.actionTo"
            :to="toast.actionTo"
            class="toast__action"
            @click="remove(toast.id)"
          >
            {{ toast.actionLabel }}
          </RouterLink>

          <button
            class="toast__close"
            :aria-label="`Dismiss notification: ${toast.message}`"
            @click="remove(toast.id)"
          >
            <X
              :size="14"
              :stroke-width="2"
            />
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>

<style scoped>
.toast-stack {
  position: fixed;
  bottom: var(--space-5);
  right: var(--space-5);
  z-index: 100;
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  max-width: 400px;
  width: calc(100vw - var(--space-6) * 2);
}

.toast {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: 12px var(--space-3);
  border-radius: var(--radius-md);
  border: 1px solid transparent;
  font-size: var(--text-sm);
  font-weight: 500;
  box-shadow: var(--shadow-md);
}

.toast--success {
  background: var(--ok-bg);
  border-color: var(--ok-border);
  color: var(--ok);
}

.toast--error {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger);
}

.toast__message {
  flex: 1;
}

.toast__action {
  font-size: var(--text-xs);
  color: inherit;
  opacity: 0.8;
  text-decoration: underline;
  white-space: nowrap;
}

.toast__close {
  display: flex;
  align-items: center;
  justify-content: center;
  background: transparent;
  border: none;
  color: inherit;
  opacity: 0.7;
  cursor: pointer;
  padding: 2px;
  border-radius: var(--radius-sm);
  flex-shrink: 0;
}

.toast__close:hover {
  opacity: 1;
}

.toast-enter-active,
.toast-leave-active {
  transition:
    opacity var(--dur-base) var(--ease-out),
    transform var(--dur-base) var(--ease-out);
}

.toast-enter-from {
  opacity: 0;
  transform: translateY(8px);
}

.toast-leave-to {
  opacity: 0;
  transform: translateX(8px);
}

@media (max-width: 768px) {
  .toast-stack {
    bottom: var(--space-4);
    left: var(--space-3);
    right: var(--space-3);
    max-width: none;
    width: auto;
  }
}
</style>
