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
import type { PrimitiveProps } from "reka-ui"
import type { HTMLAttributes } from "vue"
import type { ButtonVariants } from "."
import { Primitive } from "reka-ui"
import { cn } from "@/lib/utils"
import { buttonVariants } from "."

interface Props extends PrimitiveProps {
  variant?: ButtonVariants["variant"]
  size?: ButtonVariants["size"]
  class?: HTMLAttributes["class"]
}

const props = withDefaults(defineProps<Props>(), {
  as: "button",
})
</script>

<template>
  <Primitive
    :as="as"
    :as-child="asChild"
    :class="cn(buttonVariants({ variant, size }), props.class)"
  >
    <slot />
  </Primitive>
</template>

<style scoped>
.dl-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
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
  text-decoration: none;
  transition: background var(--dur-fast), border-color var(--dur-fast);
  white-space: nowrap;
}

/* A small button keeps the icon size its caller states (the kit's .btn.sm draws 13–14px); every
   other size draws the 16px icon. */
.dl-btn:not(.dl-btn-sm) :deep(svg) {
  width: var(--space-4);
  height: var(--space-4);
}

.dl-btn :deep(svg) {
  flex: none;
  pointer-events: none;
  color: currentColor;
  stroke: currentColor;
  stroke-width: 1.75;
}

.dl-btn-sm {
  height: calc(var(--space-6) + var(--space-1));
  padding: 0 var(--space-2-5);
  font-size: var(--text-caption);
}

.dl-btn-icon {
  width: calc(var(--space-8) + var(--space-0-5));
  padding: 0;
}

.dl-btn-icon.dl-btn-sm {
  width: calc(var(--space-6) + var(--space-1));
}

/* No DS counterpart — extends canonical contract for shadcn-vue compatibility. */
.dl-btn-lg {
  height: calc(var(--space-10) + var(--space-1));
  padding: 0 var(--space-8);
}

.dl-btn-icon.dl-btn-lg {
  width: calc(var(--space-10) + var(--space-1));
}

/* Card-action icon button: 36×36, subtle border, surface-1 background. Matches
   workload-card.html .cardact spec. Shared across Workload / Container / Node cards. */
.dl-btn-card-action {
  width: 36px;
  height: 36px;
  padding: 0;
  border: 1px solid var(--border-subtle);
  background: var(--surface-1);
  color: var(--fg-subtle);
  border-radius: var(--radius-md);
}

.dl-btn-card-action:hover:not(:disabled, [aria-disabled="true"]) {
  background: var(--surface-3);
  color: var(--fg);
  border-color: var(--border-default);
}

.dl-btn-primary {
  background: var(--primary);
  color: var(--primary-fg);
}

.dl-btn-primary:hover {
  background: var(--primary-hover);
}

.dl-btn-primary:active {
  background: var(--primary-active);
}

.dl-btn-secondary {
  border-color: var(--border-default);
  background: var(--surface-3);
}

.dl-btn-secondary:hover {
  background: var(--surface-4);
}

.dl-btn-ghost {
  background: transparent;
  color: var(--fg-muted);
}

.dl-btn-ghost:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.dl-btn-danger {
  border-color: var(--danger-border);
  background: transparent;
  color: var(--danger-fg);
}

.dl-btn-danger:hover {
  background: var(--danger-bg);
}

.dl-btn-danger-solid {
  background: var(--danger-solid);
  color: var(--fg-on-solid);
}

.dl-btn-danger-solid:hover {
  background: var(--danger-solid-hover);
}

/* No DS counterpart — extends canonical contract for shadcn-vue compatibility. */
.dl-btn-link {
  height: auto;
  padding: 0;
  background: transparent;
  color: var(--primary);
}

.dl-btn-link:hover {
  text-decoration: underline;
}

.dl-btn:disabled,
.dl-btn[aria-disabled="true"] {
  opacity: 0.45;
}

.dl-btn:disabled {
  pointer-events: none;
}

/* A control blocked with a reason carries aria-disabled and never disabled
   (components/states.md), so it keeps its place in the tab order and its reason tooltip
   stays reachable. Without the rules below such a button renders identically to an
   enabled one — full opacity, pointer cursor, live hover — while its handler swallows
   every click. Interactive states are neutralised rather than switched off with
   pointer-events, which would take the tooltip's own hover trigger with them. */
.dl-btn[aria-disabled="true"] {
  cursor: not-allowed;
}

.dl-btn-primary[aria-disabled="true"]:hover,
.dl-btn-primary[aria-disabled="true"]:active {
  background: var(--primary);
}

.dl-btn-secondary[aria-disabled="true"]:hover {
  background: var(--surface-3);
}

.dl-btn-ghost[aria-disabled="true"]:hover {
  background: transparent;
  color: var(--fg-muted);
}

.dl-btn-danger[aria-disabled="true"]:hover {
  background: transparent;
}

.dl-btn-danger-solid[aria-disabled="true"]:hover {
  background: var(--danger-solid);
}

.dl-btn-card-action[aria-disabled="true"]:hover {
  border-color: var(--border-subtle);
  background: var(--surface-1);
  color: var(--fg-subtle);
}

.dl-btn-link[aria-disabled="true"]:hover {
  text-decoration: none;
}

.dl-btn:focus-visible {
  outline: var(--space-0-5) solid var(--ring);
  outline-offset: var(--space-0-5);
}
</style>
