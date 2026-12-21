<!--
  - This file is part of Runhold.
  -
  - Copyright (c) 2026 Roberto Leinardi
  -
  - Runhold is free software: you can redistribute it and/or modify
  - it under the terms of the GNU General Public License as published by
  - the Free Software Foundation, either version 3 of the License, or
  - (at your option) any later version.
  -
  - Runhold is distributed in the hope that it will be useful,
  - but WITHOUT ANY WARRANTY; without even the implied warranty of
  - MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
  - GNU General Public License for more details.
  -
  - You should have received a copy of the GNU General Public License
  - along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
  -->

<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertCircle, Clock, X } from '@lucide/vue'
import { formatTime, normalizeTime, parseTime, type TimeValue } from '@/lib/pickers'
import { useParsedInput } from '@/composables/useParsedInput'
import { usePickerPopover } from '@/composables/usePickerPopover'

const props = withDefaults(defineProps<{
  modelValue?: TimeValue | Date | string | null
  format?: '12h' | '24h'
  showSeconds?: boolean
  minuteStep?: number
  secondStep?: number
  placeholder?: string
  label?: string
  hint?: string
  state?: 'error' | 'warning' | 'success'
  disabled?: boolean
  readonly?: boolean
  clearable?: boolean
  timezone?: string
  align?: 'start' | 'end'
}>(), {
  align: 'start',
  clearable: true,
  format: '24h',
  hint: undefined,
  label: undefined,
  minuteStep: 1,
  modelValue: null,
  placeholder: undefined,
  secondStep: 1,
  state: undefined,
  timezone: undefined,
})

const emit = defineEmits<{
  'update:modelValue': [value: TimeValue | null]
  change: [value: TimeValue | null, formatted: string]
  /** Whether the field shows typed text it refused, which the value does not reflect. */
  invalid: [value: boolean]
}>()

const { t, locale } = useI18n()
const inputId = useId()
const popoverId = useId()

const open = ref(false)
const root = ref<HTMLElement | null>(null)
const input = ref<HTMLInputElement | null>(null)

const selected = computed(() => normalizeTime(props.modelValue))
const effectiveState = computed(() => parseError.value ? 'error' : props.state)
const placeholder = computed(() => props.placeholder ?? (props.format === '12h' ? t('pickers.time.placeholder12h') : t('pickers.time.placeholder24h')))
const hours = computed(() => props.format === '12h'
  ? Array.from({ length: 12 }, (_, index) => index + 1)
  : Array.from({ length: 24 }, (_, index) => index))
const minutes = computed(() => Array.from({ length: Math.ceil(60 / props.minuteStep) }, (_, index) => index * props.minuteStep))
const seconds = computed(() => Array.from({ length: Math.ceil(60 / props.secondStep) }, (_, index) => index * props.secondStep))
// fallow-ignore-next-line complexity
const selectedHour = computed(() => {
  if (!selected.value) return props.format === '12h' ? 12 : 0
  if (props.format === '12h') return selected.value.h % 12 || 12
  return selected.value.h
})
const selectedPeriod = computed(() => (selected.value?.h ?? 0) >= 12 ? 'PM' : 'AM')

const { text, parseError, show, parseTyped } = useParsedInput({
  source: () => selected.value,
  format: (value) => formatTime(value, props.format, props.showSeconds),
  same: (a, b) => a === b || (a !== null && b !== null && a.h === b.h && a.m === b.m && (a.s ?? 0) === (b.s ?? 0)),
  parse: parseTime,
  locale: () => locale.value,
  onEmpty: () => commit(null),
  onParsed: (parsed) => commit({ h: parsed.h, m: parsed.m, s: props.showSeconds ? parsed.s ?? 0 : 0 }),
})
watch(parseError, (value) => emit('invalid', value))

const { returnFocus } = usePickerPopover({
  open,
  inside: () => [root.value],
  dismiss: () => {
    open.value = false
  },
  focusTarget: () => input.value,
})

function commit(value: TimeValue | null) {
  show(value)
  emit('update:modelValue', value)
  emit('change', value, formatTime(value, '24h', true))
}

function setPart(part: keyof TimeValue, value: number) {
  const base = selected.value ?? { h: 0, m: 0, s: 0 }
  commit({ ...base, [part]: value })
}

function setHour(value: number) {
  if (props.format === '24h') {
    setPart('h', value)
    return
  }
  const hour = selectedPeriod.value === 'PM' ? (value % 12) + 12 : value % 12
  setPart('h', hour)
}

function setPeriod(period: 'AM' | 'PM') {
  const base = selected.value ?? { h: 0, m: 0, s: 0 }
  const hour = period === 'PM' ? (base.h % 12) + 12 : base.h % 12
  commit({ ...base, h: hour })
}

function clear(event: MouseEvent) {
  event.preventDefault()
  event.stopPropagation()
  commit(null)
  returnFocus()
}
</script>

<template>
  <div
    ref="root"
    class="dl-field dl-timepicker"
    :class="{ 'is-disabled': disabled }"
  >
    <label
      v-if="label"
      :for="inputId"
      class="dl-field-label"
    >{{ label }}</label>
    <div class="dl-pick-anchor">
      <div
        class="dl-pick-input"
        :class="[
          effectiveState && `is-${effectiveState}`,
          open && 'is-open',
          readonly && 'is-readonly',
        ]"
      >
        <Clock
          :size="15"
          :stroke-width="1.75"
          aria-hidden="true"
        />
        <input
          :id="inputId"
          ref="input"
          v-model="text"
          type="text"
          inputmode="numeric"
          autocomplete="off"
          role="combobox"
          :aria-controls="open ? popoverId : undefined"
          :aria-expanded="open"
          :aria-label="label || placeholder"
          aria-haspopup="dialog"
          :aria-invalid="effectiveState === 'error'"
          :placeholder="placeholder"
          :disabled="disabled"
          :readonly="readonly"
          @focus="!readonly && (open = true)"
          @blur="parseTyped"
          @keydown.enter.prevent="parseTyped"
          @keydown.down.prevent="open = true"
          @input="parseError = false"
        >
        <span
          v-if="timezone"
          class="dl-tz"
        >{{ timezone }}</span>
        <button
          v-if="clearable && selected && !disabled && !readonly"
          class="dl-pick-clear"
          type="button"
          :aria-label="t('pickers.time.clearAriaLabel')"
          @mousedown.prevent
          @click="clear"
        >
          <X
            :size="13"
            aria-hidden="true"
          />
        </button>
        <AlertCircle
          v-if="effectiveState === 'error'"
          :size="15"
          class="dl-state-ic err"
          aria-hidden="true"
        />
      </div>

      <div
        v-if="open"
        :id="popoverId"
        class="dl-pop dl-time-pop"
        :class="`dl-pop-${align}`"
        role="dialog"
        :aria-label="t('pickers.time.chooseAriaLabel')"
      >
        <div class="dl-tcols">
          <div
            class="dl-tcol"
            role="listbox"
            :aria-label="t('pickers.time.hourAriaLabel')"
          >
            <button
              v-for="hour in hours"
              :key="hour"
              class="dl-tcell"
              :class="{ sel: hour === selectedHour }"
              type="button"
              role="option"
              :aria-selected="hour === selectedHour"
              @click="setHour(hour)"
            >
              {{ String(hour).padStart(2, '0') }}
            </button>
          </div>
          <span class="dl-tsep">:</span>
          <div
            class="dl-tcol"
            role="listbox"
            :aria-label="t('pickers.time.minuteAriaLabel')"
          >
            <button
              v-for="minute in minutes"
              :key="minute"
              class="dl-tcell"
              :class="{ sel: minute === (selected?.m ?? 0) }"
              type="button"
              role="option"
              :aria-selected="minute === (selected?.m ?? 0)"
              @click="setPart('m', minute)"
            >
              {{ String(minute).padStart(2, '0') }}
            </button>
          </div>
          <template v-if="showSeconds">
            <span class="dl-tsep">:</span>
            <div
              class="dl-tcol"
              role="listbox"
              :aria-label="t('pickers.time.secondAriaLabel')"
            >
              <button
                v-for="second in seconds"
                :key="second"
                class="dl-tcell"
                :class="{ sel: second === (selected?.s ?? 0) }"
                type="button"
                role="option"
                :aria-selected="second === (selected?.s ?? 0)"
                @click="setPart('s', second)"
              >
                {{ String(second).padStart(2, '0') }}
              </button>
            </div>
          </template>
          <div
            v-if="format === '12h'"
            class="dl-tcol dl-tcol-ap"
            role="listbox"
            :aria-label="t('pickers.time.periodAriaLabel')"
          >
            <button
              v-for="period in ['AM', 'PM'] as const"
              :key="period"
              class="dl-tcell"
              :class="{ sel: period === selectedPeriod }"
              type="button"
              role="option"
              :aria-selected="period === selectedPeriod"
              @click="setPeriod(period)"
            >
              {{ period }}
            </button>
          </div>
        </div>
      </div>
    </div>

    <div
      v-if="parseError"
      class="dl-field-hint err"
    >
      <AlertCircle :size="12" />{{ t('pickers.time.invalidTime') }}
    </div>
    <div
      v-else-if="hint"
      class="dl-field-hint"
    >
      {{ hint }}
    </div>
  </div>
</template>

<style scoped>
.dl-field {
  display: flex;
  flex-direction: column;
  gap: var(--space-1-5);
}

.dl-field-label,
.dl-field-hint {
  color: var(--fg-muted);
  font-size: var(--text-caption);
}

.dl-field-hint.err {
  color: var(--danger-fg);
}

.dl-pick-anchor {
  position: relative;
}

.dl-pick-input {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  height: calc(var(--space-8) + var(--space-1));
  padding: 0 var(--space-2-5) 0 var(--space-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-1);
  color: var(--fg);
  cursor: text;
  transition: border-color var(--dur-fast), box-shadow var(--dur-fast);
}

.dl-pick-input:hover {
  border-color: var(--border-strong);
}

.dl-pick-input.is-open,
.dl-pick-input:focus-within {
  border-color: var(--primary);
  box-shadow: 0 0 0 var(--space-1) var(--ring);
}

.dl-pick-input.is-error {
  border-color: var(--danger-border);
}

.dl-pick-input.is-readonly {
  background: var(--surface-2);
  color: var(--fg-muted);
  cursor: default;
}

.dl-pick-input input {
  min-width: 0;
  flex: 1;
  border: none;
  outline: none;
  background: transparent;
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
}

.dl-pick-input input::placeholder {
  color: var(--fg-faint);
  font-family: var(--font-sans);
}

.dl-tz {
  flex: none;
  padding: var(--space-0-5) var(--space-1-5);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  color: var(--fg-subtle);
  font-family: var(--font-mono);
  font-size: var(--text-micro);
}

.dl-pick-clear {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: var(--space-5);
  height: var(--space-5);
  border: none;
  border-radius: var(--radius-xs);
  background: transparent;
  color: var(--fg-faint);
  cursor: pointer;
}

.dl-state-ic.err {
  color: var(--danger);
}

.dl-pop {
  position: absolute;
  top: calc(100% + var(--space-1-5));
  z-index: var(--z-popover, 60);
  padding: var(--space-2);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-lg);
  background: var(--surface-1);
  box-shadow: var(--shadow-pop);
  animation: dl-pop-in var(--dur-base) var(--ease-out);
}

.dl-pop-start {
  left: 0;
}

.dl-pop-end {
  right: 0;
}

.dl-tcols {
  display: flex;
  align-items: stretch;
  gap: var(--space-1);
}

.dl-tcol {
  display: flex;
  flex-direction: column;
  gap: var(--space-0-5);
  min-width: calc(var(--space-10) + var(--space-1));
  max-height: calc(var(--space-20) * 2 + var(--space-6));
  overflow-y: auto;
  padding: 0 var(--space-0-5);
  scrollbar-width: thin;
}

.dl-tsep {
  display: flex;
  align-items: center;
  color: var(--fg-faint);
  font-family: var(--font-mono);
}

.dl-tcell {
  flex: none;
  height: calc(var(--space-8) - var(--space-0-5));
  padding: 0 var(--space-2);
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--fg-muted);
  cursor: pointer;
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  font-variant-numeric: tabular-nums;
}

.dl-tcell:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.dl-tcell.sel {
  background: var(--primary);
  color: var(--primary-fg);
  font-weight: var(--weight-semibold);
}

.dl-tcell:focus-visible {
  outline: none;
  border-color: var(--primary);
  box-shadow: 0 0 0 var(--space-0-5) var(--ring);
}

@keyframes dl-pop-in {
  from {
    transform: translateY(calc(var(--space-1) * -1)) scale(0.99);
  }

  to {
    transform: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .dl-pop {
    animation: none;
  }
}
</style>
