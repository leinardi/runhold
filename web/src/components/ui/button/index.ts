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
