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
import { computed, nextTick, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertCircle, Calendar, ChevronLeft, ChevronRight, X } from '@lucide/vue'
import {
  addDays,
  addMonths,
  clampDate,
  daysForWeek,
  formatDate,
  isoDate,
  isSameDay,
  monthGrid,
  monthName,
  parseDate,
  startOfDay,
  toDate,
} from '@/lib/pickers'
import { useParsedInput } from '@/composables/useParsedInput'
import { usePickerPopover } from '@/composables/usePickerPopover'

const props = withDefaults(defineProps<{
  modelValue?: Date | string | number | null
  min?: Date | string | number | null
  max?: Date | string | number | null
  placeholder?: string
  label?: string
  hint?: string
  state?: 'error' | 'warning' | 'success'
  disabled?: boolean
  readonly?: boolean
  clearable?: boolean
  presentation?: 'popover' | 'inline'
  align?: 'start' | 'end'
  firstDayOfWeek?: number
  rangeFrom?: Date | null
  rangeTo?: Date | null
}>(), {
  align: 'start',
  clearable: true,
  firstDayOfWeek: 0,
  hint: undefined,
  label: undefined,
  max: undefined,
  min: undefined,
  modelValue: null,
  placeholder: undefined,
  presentation: 'popover',
  rangeFrom: null,
  rangeTo: null,
  state: undefined,
})

const emit = defineEmits<{
  'update:modelValue': [value: Date | null]
  change: [value: Date | null, formatted: string]
  /** Whether the field shows typed text it refused, which the value does not reflect. */
  invalid: [value: boolean]
}>()

const { t, locale } = useI18n()
const inputId = useId()
const popoverId = useId()

const open = ref(props.presentation === 'inline')
const root = ref<HTMLElement | null>(null)
const input = ref<HTMLInputElement | null>(null)
const grid = ref<HTMLElement | null>(null)

const selected = computed(() => toDate(props.modelValue))
const minDate = computed(() => toDate(props.min))
const maxDate = computed(() => toDate(props.max))
const viewMonth = ref(startOfDay(selected.value ?? new Date()))
const focusDate = ref(startOfDay(selected.value ?? new Date()))
const weeks = computed(() => monthGrid(viewMonth.value, props.firstDayOfWeek))
const weekDays = computed(() => daysForWeek(locale.value, props.firstDayOfWeek))
const effectiveState = computed(() => parseError.value ? 'error' : props.state)
const effectivePlaceholder = computed(() => props.placeholder ?? t('pickers.date.placeholder'))

const { text, parseError, show, parseTyped } = useParsedInput({
  source: () => selected.value,
  format: formatDate,
  same: (a, b) => (a?.getTime() ?? null) === (b?.getTime() ?? null),
  parse: parseDate,
  locale: () => locale.value,
  onEmpty: () => commit(null),
  onParsed: (parsed) => {
    // A date outside the bounds is refused like one that could not be read, not dropped unseen.
    if (disabledDate(parsed)) {
      parseError.value = true
      return
    }
    choose(parsed)
  },
})
watch(parseError, (value) => emit('invalid', value))

// A press outside closes the popover; the inline calendar has none to close.
const { returnFocus } = usePickerPopover({
  open,
  inside: () => [root.value],
  dismiss: () => setOpen(false),
  focusTarget: () => input.value,
})

watch(selected, (value) => {
  if (value) {
    viewMonth.value = new Date(value.getFullYear(), value.getMonth(), 1)
    focusDate.value = startOfDay(value)
  }
}, { immediate: true })

watch(() => props.presentation, (value) => {
  if (value === 'inline') open.value = true
})

function disabledDate(value: Date): boolean {
  const day = startOfDay(value)
  return Boolean((minDate.value && day < startOfDay(minDate.value)) || (maxDate.value && day > startOfDay(maxDate.value)))
}

function setOpen(value: boolean) {
  if (props.presentation === 'inline') return
  open.value = value
}

function commit(value: Date | null) {
  const clamped = value ? clampDate(value, minDate.value, maxDate.value) : null
  show(clamped)
  emit('update:modelValue', clamped)
  emit('change', clamped, isoDate(clamped))
}

function choose(value: Date) {
  if (disabledDate(value)) return
  commit(startOfDay(value))
  setOpen(false)
  returnFocus(true)
}

function clear(event: MouseEvent) {
  event.preventDefault()
  event.stopPropagation()
  commit(null)
  returnFocus()
}

function moveFocus(next: Date) {
  const clamped = clampDate(next, minDate.value, maxDate.value)
  focusDate.value = startOfDay(clamped)
  if (clamped.getMonth() !== viewMonth.value.getMonth() || clamped.getFullYear() !== viewMonth.value.getFullYear()) {
    viewMonth.value = new Date(clamped.getFullYear(), clamped.getMonth(), 1)
  }
  void nextTick(() => {
    const button = grid.value?.querySelector<HTMLButtonElement>('[data-focus="true"]')
    button?.focus()
  })
}

// fallow-ignore-next-line complexity
function onDayKeydown(event: KeyboardEvent, value: Date) {
  const byWeek = 7
  switch (event.key) {
    case 'ArrowLeft':
      event.preventDefault()
      moveFocus(addDays(value, -1))
      break
    case 'ArrowRight':
      event.preventDefault()
      moveFocus(addDays(value, 1))
      break
    case 'ArrowUp':
      event.preventDefault()
      moveFocus(addDays(value, -byWeek))
      break
    case 'ArrowDown':
      event.preventDefault()
      moveFocus(addDays(value, byWeek))
      break
    case 'PageUp':
      event.preventDefault()
      moveFocus(addMonths(value, event.shiftKey ? -12 : -1))
      break
    case 'PageDown':
      event.preventDefault()
      moveFocus(addMonths(value, event.shiftKey ? 12 : 1))
      break
    case 'Enter':
    case ' ':
      event.preventDefault()
      choose(value)
      break
  }
}

function inRange(value: Date): boolean {
  if (!props.rangeFrom || !props.rangeTo) return false
  const time = startOfDay(value).getTime()
  return time >= startOfDay(props.rangeFrom).getTime() && time <= startOfDay(props.rangeTo).getTime()
}
</script>

<template>
  <div
    ref="root"
    class="dl-field dl-datepicker"
    :class="{ 'is-disabled': disabled }"
  >
    <label
      v-if="label"
      :for="inputId"
      class="dl-field-label"
    >{{ label }}</label>

    <div
      v-if="presentation !== 'inline'"
      class="dl-pick-anchor"
    >
      <div
        class="dl-pick-input"
        :class="[
          effectiveState && `is-${effectiveState}`,
          open && 'is-open',
          readonly && 'is-readonly',
        ]"
      >
        <Calendar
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
          :aria-label="label || effectivePlaceholder"
          aria-haspopup="dialog"
          :aria-invalid="effectiveState === 'error'"
          :placeholder="effectivePlaceholder"
          :disabled="disabled"
          :readonly="readonly"
          @focus="!readonly && setOpen(true)"
          @blur="parseTyped"
          @keydown.enter.prevent="parseTyped"
          @keydown.down.prevent="setOpen(true)"
          @input="parseError = false"
        >
        <button
          v-if="clearable && selected && !disabled && !readonly"
          class="dl-pick-clear"
          type="button"
          :aria-label="t('pickers.date.clearAriaLabel')"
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
        class="dl-pop"
        :class="`dl-pop-${align}`"
        role="dialog"
        :aria-label="t('pickers.date.chooseAriaLabel')"
      >
        <div class="dl-cal">
          <div class="dl-cal-head">
            <button
              class="dl-cal-nav"
              type="button"
              :aria-label="t('pickers.date.prevMonthAriaLabel')"
              @click="viewMonth = addMonths(viewMonth, -1)"
            >
              <ChevronLeft :size="16" />
            </button>
            <span class="dl-cal-title">{{ monthName(viewMonth, locale) }}</span>
            <button
              class="dl-cal-nav"
              type="button"
              :aria-label="t('pickers.date.nextMonthAriaLabel')"
              @click="viewMonth = addMonths(viewMonth, 1)"
            >
              <ChevronRight :size="16" />
            </button>
          </div>
          <table
            ref="grid"
            class="dl-cal-grid"
            role="grid"
          >
            <thead>
              <tr>
                <th
                  v-for="(day, index) in weekDays"
                  :key="index"
                  scope="col"
                >
                  {{ day }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(week, weekIndex) in weeks"
                :key="weekIndex"
              >
                <td
                  v-for="day in week"
                  :key="day.toISOString()"
                  class="dl-day-cell"
                  :class="{ 'in-range': inRange(day), 'range-end': isSameDay(day, rangeFrom) || isSameDay(day, rangeTo) }"
                  role="gridcell"
                >
                  <button
                    class="dl-day"
                    :class="{
                      out: day.getMonth() !== viewMonth.getMonth(),
                      today: isSameDay(day, new Date()),
                      sel: isSameDay(day, selected),
                    }"
                    type="button"
                    :disabled="disabledDate(day)"
                    :tabindex="isSameDay(day, focusDate) ? 0 : -1"
                    :data-focus="isSameDay(day, focusDate) ? 'true' : undefined"
                    @click="choose(day)"
                    @keydown="onDayKeydown($event, day)"
                  >
                    {{ day.getDate() }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>

    <div
      v-else
      class="dl-pop dl-pop-inline"
      role="dialog"
      :aria-label="t('pickers.date.calendarAriaLabel')"
    >
      <div class="dl-cal">
        <div class="dl-cal-head">
          <button
            class="dl-cal-nav"
            type="button"
            :aria-label="t('pickers.date.prevMonthAriaLabel')"
            @click="viewMonth = addMonths(viewMonth, -1)"
          >
            <ChevronLeft :size="16" />
          </button>
          <span class="dl-cal-title">{{ monthName(viewMonth, locale) }}</span>
          <button
            class="dl-cal-nav"
            type="button"
            :aria-label="t('pickers.date.nextMonthAriaLabel')"
            @click="viewMonth = addMonths(viewMonth, 1)"
          >
            <ChevronRight :size="16" />
          </button>
        </div>
        <table
          ref="grid"
          class="dl-cal-grid"
          role="grid"
        >
          <thead>
            <tr>
              <th
                v-for="(day, index) in weekDays"
                :key="index"
                scope="col"
              >
                {{ day }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(week, weekIndex) in weeks"
              :key="weekIndex"
            >
              <td
                v-for="day in week"
                :key="day.toISOString()"
                class="dl-day-cell"
                :class="{ 'in-range': inRange(day), 'range-end': isSameDay(day, rangeFrom) || isSameDay(day, rangeTo) }"
                role="gridcell"
              >
                <button
                  class="dl-day"
                  :class="{
                    out: day.getMonth() !== viewMonth.getMonth(),
                    today: isSameDay(day, new Date()),
                    sel: isSameDay(day, selected),
                  }"
                  type="button"
                  :disabled="disabledDate(day)"
                  :tabindex="isSameDay(day, focusDate) ? 0 : -1"
                  :data-focus="isSameDay(day, focusDate) ? 'true' : undefined"
                  @click="choose(day)"
                  @keydown="onDayKeydown($event, day)"
                >
                  {{ day.getDate() }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div
      v-if="parseError"
      class="dl-field-hint err"
    >
      <AlertCircle :size="12" />{{ t('pickers.date.invalidDate') }}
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

.dl-field-label {
  color: var(--fg-muted);
  font-size: var(--text-caption);
  font-weight: var(--weight-medium);
}

.dl-field-hint {
  display: flex;
  align-items: center;
  gap: var(--space-1-5);
  color: var(--fg-subtle);
  font-size: var(--text-micro);
}

.dl-field-hint.err {
  color: var(--danger-fg);
}

.dl-pick-anchor {
  position: relative;
  display: block;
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

.dl-pick-clear:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.dl-state-ic.err {
  color: var(--danger);
}

.dl-pop {
  position: absolute;
  top: calc(100% + var(--space-1-5));
  z-index: var(--z-popover, 60);
  max-width: calc(100vw - var(--space-4));
  padding: var(--space-3);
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

.dl-pop-inline {
  position: static;
  display: inline-block;
  box-shadow: none;
  animation: none;
}

.dl-cal {
  width: calc(var(--space-16) * 4);
  user-select: none;
}

.dl-cal-head {
  display: flex;
  align-items: center;
  gap: var(--space-1);
  margin-bottom: var(--space-2);
}

.dl-cal-nav {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: calc(var(--space-6) + var(--space-1));
  height: calc(var(--space-6) + var(--space-1));
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--fg-muted);
  cursor: pointer;
}

.dl-cal-nav:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.dl-cal-nav:focus-visible,
.dl-day:focus-visible {
  outline: none;
  border-color: var(--primary);
  box-shadow: 0 0 0 var(--space-0-5) var(--ring);
}

.dl-cal-title {
  flex: 1;
  color: var(--fg);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  text-align: center;
}

.dl-cal-grid {
  width: 100%;
  border-collapse: collapse;
  table-layout: fixed;
}

.dl-cal-grid th {
  padding: var(--space-1) 0;
  color: var(--fg-faint);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-align: center;
  text-transform: uppercase;
}

.dl-day-cell {
  padding: var(--space-0-5);
  text-align: center;
}

.dl-day-cell.in-range {
  background: var(--primary-bg);
}

.dl-day {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: calc(var(--space-8) - var(--space-0-5));
  height: calc(var(--space-8) - var(--space-0-5));
  margin: 0 auto;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--fg);
  cursor: pointer;
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  font-variant-numeric: tabular-nums;
  transition: background var(--dur-fast), color var(--dur-fast);
}

.dl-day:hover:not(:disabled) {
  background: var(--surface-3);
}

.dl-day.out {
  color: var(--fg-faint);
}

.dl-day.today {
  color: var(--primary);
  box-shadow: inset 0 0 0 1px var(--primary-border);
  font-weight: var(--weight-bold);
}

.dl-day.sel,
.dl-day-cell.range-end .dl-day {
  background: var(--primary);
  color: var(--primary-fg);
  box-shadow: none;
}

.dl-day:disabled {
  color: var(--fg-faint);
  cursor: not-allowed;
  opacity: 0.4;
  text-decoration: line-through;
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
