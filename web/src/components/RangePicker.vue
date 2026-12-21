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
import type { CSSProperties } from 'vue'
import { computed, nextTick, ref, useId, watch } from 'vue'
import { useEventListener, useIntervalFn } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { AlertCircle, CalendarRange, Check, ChevronDown } from '@lucide/vue'
import DatePicker from '@/components/DatePicker.vue'
import TimePicker from '@/components/TimePicker.vue'
import {
  formatDate,
  formatDayTime,
  humanDuration,
  resolvePreset,
  timeOf,
  toDate,
  type DateRangeValue,
  type RangePreset,
  type TimeValue,
  withTime,
} from '@/lib/pickers'
import { usePickerPopover } from '@/composables/usePickerPopover'

const props = withDefaults(defineProps<{
  modelValue?: DateRangeValue | null
  mode?: 'datetime' | 'date'
  presets?: Array<string | RangePreset>
  defaultPreset?: string
  min?: Date | string | number | null
  max?: Date | string | number | null
  // The end may not be later than the moment it is checked. A `max` of `new Date()` is frozen at
  // render, so a relative preset picked later ends after it and is refused.
  notAfterNow?: boolean
  minDurationMs?: number
  maxDurationMs?: number
  placeholder?: string
  label?: string
  hint?: string
  clearable?: boolean
  align?: 'start' | 'end'
  triggerClass?: string
  minuteStep?: number
}>(), {
  align: 'end',
  clearable: true,
  defaultPreset: undefined,
  hint: undefined,
  label: undefined,
  max: undefined,
  maxDurationMs: undefined,
  minuteStep: 1,
  min: undefined,
  minDurationMs: undefined,
  mode: 'datetime',
  notAfterNow: false,
  modelValue: null,
  placeholder: undefined,
  presets: () => ['15m', '1h', '6h', '24h', '7d'],
  triggerClass: undefined,
})

const emit = defineEmits<{
  'update:modelValue': [value: DateRangeValue | null]
  change: [value: DateRangeValue | null, presetKey: string | null]
}>()

const { t, locale } = useI18n()
const triggerId = useId()
const popoverId = useId()

const resolvedPresets = computed(() => props.presets.map(preset => resolvePreset(t, preset)))
const seedPreset = computed(() => props.defaultPreset ? resolvedPresets.value.find((preset) => preset.key === props.defaultPreset) : undefined)
const committed = ref<DateRangeValue | null>(normalizeRange(props.modelValue) ?? seedPreset.value?.getRange() ?? null)
const committedPreset = ref<string | null>(seedPreset.value?.key ?? null)
const draft = ref<DateRangeValue>(committed.value ?? { from: null, to: null })
const activePreset = ref<string | null>(committedPreset.value)
const touched = ref(false)
const open = ref(false)
const trigger = ref<HTMLButtonElement | null>(null)
const popover = ref<HTMLElement | null>(null)
const popoverStyle = ref<CSSProperties>({ visibility: 'hidden' })

const minDate = computed(() => toDate(props.min))
const maxDate = computed(() => toDate(props.max))
// "Now" moves on while the picker stays open, so an end that was too late can become valid with no
// edit. The tick only makes the cached validation and the calendars re-read the clock; each read
// still takes the current time, so a commit checks against the moment it happens.
const clockTick = ref(0)
const clock = useIntervalFn(() => { clockTick.value += 1 }, 1000, { immediate: false })
watch(
  () => open.value && props.notAfterNow,
  (ticking) => (ticking ? clock.resume() : clock.pause()),
  { immediate: true },
)

function latestDate(): Date | null {
  if (!props.notAfterNow) return maxDate.value
  void clockTick.value

  return new Date()
}
const validation = computed(() => validateRange(draft.value))
// A field that refused its typed text still shows it while the draft keeps the value before it, so
// Apply waits until the operator fixes or clears the text: the range applied is the one on screen.
const refusedFields = ref<Record<string, boolean>>({})
const canApply = computed(() => validation.value.ok && !Object.values(refusedFields.value).some(Boolean))

function setRefused(field: string, refused: boolean) {
  refusedFields.value = { ...refusedFields.value, [field]: refused }
}
// fallow-ignore-next-line complexity
const triggerLabel = computed(() => {
  if (committedPreset.value) {
    const preset = resolvedPresets.value.find((item) => item.key === committedPreset.value)
    if (preset) return preset.label
  }
  if (!committed.value?.from || !committed.value.to) return null
  const format = props.mode === 'date' ? formatDate : formatDayTime
  return `${format(committed.value.from, locale.value)} -> ${format(committed.value.to, locale.value)}`
})
const effectivePlaceholder = computed(() => props.placeholder ?? t('pickers.range.placeholder'))
const durationLabel = computed(() => {
  if (!validation.value.ok || !draft.value.from || !draft.value.to) return ''
  return humanDuration(t, draft.value.to.getTime() - draft.value.from.getTime())
})

function normalizeRange(value: DateRangeValue | null | undefined): DateRangeValue | null {
  if (!value) return null
  return { from: toDate(value.from), to: toDate(value.to) }
}

// fallow-ignore-next-line complexity
function validateRange(value: DateRangeValue): { ok: boolean; message: string | null } {
  if (!value.from || !value.to) return { ok: false, message: value.from || value.to ? t('pickers.range.validation.bothRequired') : null }
  if (value.from > value.to) return { ok: false, message: t('pickers.range.validation.startBeforeEnd') }
  if (minDate.value && value.from < minDate.value) return { ok: false, message: t('pickers.range.validation.startTooEarly') }
  const latest = latestDate()
  if (latest && value.to > latest) return { ok: false, message: t('pickers.range.validation.endTooLate') }
  const duration = value.to.getTime() - value.from.getTime()
  if (props.minDurationMs && duration < props.minDurationMs) return { ok: false, message: t('pickers.range.validation.tooShort') }
  if (props.maxDurationMs && duration > props.maxDurationMs) return { ok: false, message: t('pickers.range.validation.tooLong') }
  return { ok: true, message: null }
}

function openPicker() {
  const preset = committedPreset.value ? resolvedPresets.value.find((item) => item.key === committedPreset.value) : undefined
  draft.value = preset?.getRange() ?? committed.value ?? { from: null, to: null }
  activePreset.value = committedPreset.value
  refusedFields.value = {}
  touched.value = false
  open.value = true
  void nextTick(placePopover)
}

function closePicker() {
  open.value = false
}

function cancel() {
  draft.value = committed.value ?? { from: null, to: null }
  activePreset.value = committedPreset.value
  closePicker()
  returnFocus()
}

function commit(value = draft.value, presetKey = activePreset.value) {
  const checked = validateRange(value)
  touched.value = true
  if (!checked.ok || !canApply.value) return
  committed.value = { from: value.from, to: value.to }
  committedPreset.value = presetKey
  emit('update:modelValue', committed.value)
  emit('change', committed.value, presetKey)
  closePicker()
  returnFocus()
}

function clearAll() {
  draft.value = { from: null, to: null }
  activePreset.value = null
  committed.value = null
  committedPreset.value = null
  touched.value = true
  emit('update:modelValue', null)
  emit('change', null, null)
}

function choosePreset(preset: RangePreset) {
  activePreset.value = preset.key
  draft.value = preset.getRange()
  touched.value = true
}

function setFromDate(value: Date | null) {
  activePreset.value = null
  touched.value = true
  draft.value = { ...draft.value, from: withTime(value, timeOf(draft.value.from)) }
}

function setToDate(value: Date | null) {
  activePreset.value = null
  touched.value = true
  draft.value = { ...draft.value, to: withTime(value, timeOf(draft.value.to), true) }
}

function setFromTime(value: TimeValue | null) {
  activePreset.value = null
  touched.value = true
  draft.value = { ...draft.value, from: withTime(draft.value.from ?? new Date(), value) }
}

function setToTime(value: TimeValue | null) {
  activePreset.value = null
  touched.value = true
  draft.value = { ...draft.value, to: withTime(draft.value.to ?? new Date(), value, true) }
}

// fallow-ignore-next-line complexity
function placePopover() {
  if (!trigger.value || !popover.value) return
  const rect = trigger.value.getBoundingClientRect()
  const popRect = popover.value.getBoundingClientRect()
  const pad = 10
  let left = props.align === 'end' ? rect.right - popRect.width : rect.left
  left = Math.max(pad, Math.min(left, window.innerWidth - popRect.width - pad))
  let top = rect.bottom + 6
  if (top + popRect.height > window.innerHeight - pad) top = Math.max(pad, rect.top - popRect.height - 6)
  popoverStyle.value = {
    left: `${Math.round(left)}px`,
    top: `${Math.round(top)}px`,
  }
}

// A press outside or Escape cancels the draft rather than committing it.
const { returnFocus } = usePickerPopover({
  open,
  inside: () => [trigger.value, popover.value],
  dismiss: cancel,
  escape: true,
  focusTarget: () => trigger.value,
})

const _winTarget = computed(() => open.value ? window : null)
useEventListener(_winTarget, 'resize', placePopover)
useEventListener(_winTarget, 'scroll', placePopover, { capture: true })
</script>

<template>
  <div class="dl-field dl-rangepicker">
    <label
      v-if="label"
      :for="triggerId"
      class="dl-field-label"
    >{{ label }}</label>
    <div class="dl-pick-anchor">
      <button
        :id="triggerId"
        ref="trigger"
        class="dl-range-trigger"
        :class="[open && 'is-open', triggerClass]"
        type="button"
        aria-haspopup="dialog"
        :aria-controls="open ? popoverId : undefined"
        :aria-expanded="open"
        @click="open ? cancel() : openPicker()"
      >
        <CalendarRange
          :size="15"
          :stroke-width="1.75"
          aria-hidden="true"
        />
        <span
          class="dl-range-label"
          :class="{ ph: !triggerLabel }"
        >{{ triggerLabel || effectivePlaceholder }}</span>
        <ChevronDown
          :size="14"
          class="dl-range-caret"
          aria-hidden="true"
        />
      </button>

      <Teleport to="body">
        <div
          v-if="open"
          :id="popoverId"
          ref="popover"
          class="dl-pop dl-range-pop"
          :style="popoverStyle"
          role="dialog"
          :aria-label="t('pickers.range.popoverAriaLabel')"
        >
          <div
            v-if="resolvedPresets.length"
            class="dl-range-rail"
            role="group"
            :aria-label="t('pickers.range.presetsAriaLabel')"
          >
            <button
              v-for="preset in resolvedPresets"
              :key="preset.key"
              class="dl-range-presetrow"
              :class="{ active: activePreset === preset.key }"
              type="button"
              :disabled="preset.disabled"
              :aria-pressed="activePreset === preset.key"
              @click="choosePreset(preset)"
            >
              {{ preset.label }}
              <Check
                v-if="activePreset === preset.key"
                :size="14"
                aria-hidden="true"
              />
            </button>
          </div>

          <div class="dl-range-main">
            <div class="dl-range-fields">
              <div class="dl-range-row">
                <span class="dl-range-collbl">{{ t('pickers.range.from') }}</span>
                <div class="dl-range-inputs">
                  <DatePicker
                    :model-value="draft.from"
                    :min="min"
                    :max="draft.to || latestDate()"
                    :clearable="false"
                    :placeholder="t('pickers.range.startDate')"
                    @update:model-value="setFromDate"
                    @invalid="setRefused('fromDate', $event)"
                  />
                  <TimePicker
                    v-if="mode === 'datetime'"
                    :model-value="timeOf(draft.from)"
                    :minute-step="minuteStep"
                    :clearable="false"
                    :placeholder="t('pickers.range.startTime')"
                    @update:model-value="setFromTime"
                    @invalid="setRefused('fromTime', $event)"
                  />
                </div>
              </div>

              <div class="dl-range-row">
                <span class="dl-range-collbl">{{ t('pickers.range.to') }}</span>
                <div class="dl-range-inputs">
                  <DatePicker
                    :model-value="draft.to"
                    :min="draft.from || minDate"
                    :max="latestDate()"
                    :clearable="false"
                    :placeholder="t('pickers.range.endDate')"
                    @update:model-value="setToDate"
                    @invalid="setRefused('toDate', $event)"
                  />
                  <TimePicker
                    v-if="mode === 'datetime'"
                    :model-value="timeOf(draft.to)"
                    :minute-step="minuteStep"
                    :clearable="false"
                    :placeholder="t('pickers.range.endTime')"
                    @update:model-value="setToTime"
                    @invalid="setRefused('toTime', $event)"
                  />
                </div>
              </div>
            </div>

            <DatePicker
              presentation="inline"
              :model-value="draft.from"
              :range-from="draft.from"
              :range-to="draft.to"
              @update:model-value="(value) => draft.from && !draft.to ? setToDate(value) : setFromDate(value)"
            />

            <div class="dl-range-foot">
              <div
                class="dl-range-msg"
                :class="{ err: touched && validation.message }"
              >
                <template v-if="touched && validation.message">
                  <AlertCircle
                    :size="13"
                    aria-hidden="true"
                  />
                  {{ validation.message }}
                </template>
                <span
                  v-else-if="durationLabel"
                  class="dl-range-dur"
                >{{ durationLabel }}</span>
              </div>
              <div class="dl-range-actions">
                <button
                  v-if="clearable && (committed || draft.from || draft.to)"
                  class="btn ghost sm"
                  type="button"
                  @click="clearAll"
                >
                  {{ t('pickers.range.clear') }}
                </button>
                <button
                  class="btn secondary sm"
                  type="button"
                  @click="cancel"
                >
                  {{ t('pickers.range.cancel') }}
                </button>
                <button
                  class="btn primary sm"
                  type="button"
                  :disabled="!canApply"
                  @click="commit()"
                >
                  {{ t('pickers.range.apply') }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </Teleport>
    </div>
    <div
      v-if="hint"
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

.dl-pick-anchor {
  position: relative;
}

.dl-range-trigger {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
  max-width: 100%;
  height: calc(var(--space-8) + var(--space-1));
  padding: 0 var(--space-2-5) 0 var(--space-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-1);
  color: var(--fg);
  cursor: pointer;
  transition: border-color var(--dur-fast), box-shadow var(--dur-fast);
}

.dl-range-trigger:hover {
  border-color: var(--border-strong);
}

.dl-range-trigger.is-open,
.dl-range-trigger:focus-visible {
  outline: none;
  border-color: var(--primary);
  box-shadow: 0 0 0 var(--space-1) var(--ring);
}

.dl-range-label {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  text-align: left;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dl-range-label.ph,
.dl-range-caret {
  color: var(--fg-faint);
}

.dl-pop {
  position: fixed;
  z-index: var(--z-popover, 70);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-lg);
  background: var(--surface-1);
  box-shadow: var(--shadow-pop);
  animation: dl-pop-in var(--dur-base) var(--ease-out);
}

.dl-range-pop {
  display: flex;
  max-width: calc(100vw - var(--space-4));
}

.dl-range-rail {
  display: flex;
  flex: none;
  flex-direction: column;
  gap: var(--space-0-5);
  width: calc(var(--space-20) * 2 + var(--space-2));
  padding: var(--space-2);
  border-right: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg) 0 0 var(--radius-lg);
  background: var(--surface-2);
}

.dl-range-presetrow {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: var(--space-8);
  padding: 0 var(--space-2-5);
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--fg-muted);
  cursor: pointer;
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  text-align: left;
  white-space: nowrap;
}

.dl-range-presetrow:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.dl-range-presetrow.active {
  border-color: var(--primary-border);
  background: var(--primary-bg);
  color: var(--primary);
}

.dl-range-main {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  width: calc(var(--space-20) * 4 - var(--space-5));
  padding: var(--space-3);
}

.dl-range-fields,
.dl-range-row {
  display: flex;
  flex-direction: column;
}

.dl-range-fields {
  gap: var(--space-2-5);
}

.dl-range-row {
  gap: var(--space-1-5);
}

.dl-range-inputs {
  display: flex;
  align-items: flex-start;
  gap: var(--space-2);
}

.dl-range-inputs :deep(.dl-field) {
  min-width: 0;
  flex: 1 1 auto;
}

.dl-range-collbl {
  color: var(--fg-faint);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
}

.dl-range-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
  padding-top: var(--space-3);
  border-top: 1px solid var(--border-subtle);
}

.dl-range-msg {
  display: flex;
  align-items: center;
  min-height: var(--space-4-5);
  gap: var(--space-1-5);
  color: var(--fg-subtle);
  font-size: var(--text-micro);
}

.dl-range-msg.err {
  color: var(--danger-fg);
}

.dl-range-dur {
  color: var(--fg-subtle);
  font-family: var(--font-mono);
}

.dl-range-actions {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
  height: calc(var(--space-8) + var(--space-0-5));
  padding: 0 var(--space-3-5);
  border: 1px solid transparent;
  border-radius: var(--radius-md);
  color: var(--fg);
  cursor: pointer;
  font-family: var(--font-sans);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  transition: background var(--dur-fast), border-color var(--dur-fast);
  white-space: nowrap;
}

.btn.sm {
  height: calc(var(--space-6) + var(--space-1));
  padding: 0 var(--space-2-5);
  font-size: var(--text-caption);
}

.btn.primary {
  background: var(--primary);
  color: var(--primary-fg);
}

.btn.secondary {
  border-color: var(--border-default);
  background: var(--surface-3);
}

.btn.ghost {
  background: transparent;
  color: var(--fg-muted);
}

.btn.ghost:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.btn:disabled {
  opacity: 0.45;
  pointer-events: none;
}

.btn:focus-visible {
  outline: var(--space-0-5) solid var(--ring);
  outline-offset: var(--space-0-5);
}

.dl-range-trigger.logs-rangepick {
  height: calc(var(--space-6) + var(--space-1));
  padding: 0 var(--space-2) 0 var(--space-2-5);
  background: var(--surface-2);
}

.dl-range-trigger.logs-rangepick .dl-range-label {
  max-width: calc(var(--space-20) * 2 + var(--space-8));
  font-size: var(--text-caption);
}

@keyframes dl-pop-in {
  from {
    transform: translateY(calc(var(--space-1) * -1)) scale(0.99);
  }

  to {
    transform: none;
  }
}

@media (max-width: 768px) {
  .dl-range-pop {
    flex-direction: column;
    width: calc(100vw - var(--space-6));
  }

  .dl-range-rail {
    flex-direction: row;
    width: auto;
    overflow-x: auto;
    border-right: none;
    border-bottom: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg) var(--radius-lg) 0 0;
  }

  .dl-range-main {
    width: auto;
  }

  .dl-range-inputs,
  .dl-range-foot {
    flex-direction: column;
    align-items: stretch;
  }
}

@media (prefers-reduced-motion: reduce) {
  .dl-pop {
    animation: none;
  }
}
</style>
