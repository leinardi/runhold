<script setup lang="ts">
import { computed } from 'vue'
import { ShieldAlert, AlertTriangle } from '@lucide/vue'
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogCancel,
  AlertDialogAction,
} from '@/components/ui/alert-dialog'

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
  <AlertDialog
    :open="open"
    @update:open="(v) => !v && emit('cancel')"
  >
    <AlertDialogContent class="max-w-[420px] gap-4">
      <AlertDialogHeader class="gap-3">
        <div class="flex items-center gap-3">
          <ShieldAlert
            v-if="isBlocked"
            class="shrink-0 text-[var(--danger)]"
            :size="20"
            :stroke-width="1.75"
            aria-hidden="true"
          />
          <AlertTriangle
            v-else
            class="shrink-0 text-[var(--warn)]"
            :size="20"
            :stroke-width="1.75"
            aria-hidden="true"
          />
          <AlertDialogTitle>{{ title }}</AlertDialogTitle>
        </div>
        <AlertDialogDescription>{{ description }}</AlertDialogDescription>
      </AlertDialogHeader>

      <div
        v-if="isBlocked"
        class="block-notice"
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
        class="iac-note"
      >
        DriftLock only modifies runtime state — your deployment definition remains unchanged.
      </p>

      <AlertDialogFooter>
        <AlertDialogCancel @click="emit('cancel')">
          Cancel
        </AlertDialogCancel>
        <AlertDialogAction
          :disabled="isBlocked"
          class="bg-[var(--danger)] text-white hover:brightness-110 disabled:opacity-50 disabled:cursor-not-allowed"
          @click="!isBlocked && emit('confirm')"
        >
          {{ confirmLabel ?? 'Confirm' }}
        </AlertDialogAction>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>

<style scoped>
.block-notice {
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

.iac-note {
  font-size: var(--text-xs);
  color: var(--fg-faint);
  margin: 0;
}
</style>
