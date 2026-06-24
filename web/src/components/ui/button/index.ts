/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

// fallow-ignore-file circular-dependency
import type { VariantProps } from "class-variance-authority"
import { cva } from "class-variance-authority"

export { default as Button } from "./Button.vue"

export const buttonVariants = cva(
  "dl-btn",
  {
    variants: {
      variant: {
        default: "dl-btn-primary",
        destructive: "dl-btn-danger-solid",
        outline: "dl-btn-secondary",
        secondary: "dl-btn-secondary",
        ghost: "dl-btn-ghost",
        link: "dl-btn-link",
        danger: "dl-btn-danger",
        "danger-solid": "dl-btn-danger-solid",
        "card-action": "dl-btn-card-action",
      },
      size: {
        "default": "",
        "sm": "dl-btn-sm",
        "lg": "dl-btn-lg",
        "icon": "dl-btn-icon",
        "icon-sm": "dl-btn-icon dl-btn-sm",
        "icon-lg": "dl-btn-icon dl-btn-lg", // No DS counterpart — shadcn-vue compat
      },
    },
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  },
)

export type ButtonVariants = VariantProps<typeof buttonVariants>
